package adf

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Editing a document as markdown. Only what markdown carries both ways
// is offered as text: paragraphs, headings, lists, tasks, decisions, code,
// quotes, rules, panels, expands, plain tables, and bold / italic / code /
// strike / underline / sub / sup / colour / link text. Before a document
// is handed out, it is turned into markdown and back and must come out the
// same, so saving an edit never drops a mention or a merged cell.

// editableBlocks and editableMarks are the node and mark types the round
// trip keeps.
var (
	editableBlocks = []string{"doc", "paragraph", "heading", "bulletList", "orderedList", "listItem",
		"codeBlock", "blockquote", "rule", "text", "hardBreak", "emoji", "panel", "expand",
		"table", "tableRow", "tableHeader", "tableCell", "taskList", "taskItem", "decisionList", "decisionItem",
		"mention", "status", "date", "inlineCard", "blockCard"}
	editableMarks = []string{"strong", "em", "code", "strike", "link", "underline", "subsup", "textColor", "backgroundColor"}
)

// containerTypes are blocks whose own attributes markdown can't carry but
// whose content it can: they edit as their blocks between
// <!-- block:N … --> and <!-- /block -->, the node itself kept.
var containerTypes = []string{"panel", "expand", "nestedExpand", "blockquote", "bodiedSyncBlock",
	"layoutSection", "layoutColumn", "bodiedExtension"}

// panelTypes are the panels <!-- panel:type --> names.
var panelTypes = []string{"info", "note", "success", "warning", "error"}

// Editable is a document as markdown to edit. Blocks markdown can't keep
// (a table, a paragraph with a mention) stand in it as placeholder lines,
// <!-- keep:N … -->, and are put back from Kept[N-1] untouched on save.
type Editable struct {
	Markdown string
	Kept     []json.RawMessage
}

// keepLine matches a placeholder line; its number picks the kept block.
var keepLine = regexp.MustCompile(`^<!-- keep:(\d+)\b.*-->$`)

// keepInline matches an inline placeholder, ⟦3 @Ada Lovelace⟧, standing for
// a kept mention, emoji, date and the like inside editable text.
var keepInline = regexp.MustCompile(`⟦(\d+)[^⟦⟧\n]*⟧`)

// inlineKeepTypes are the leaf inline nodes kept as inline placeholders.
var inlineKeepTypes = []string{"mention", "emoji", "inlineCard", "date", "status", "mediaInline", "placeholder", "inlineExtension"}

// ToEditable is raw as markdown to edit, or why it can't be.
func ToEditable(raw json.RawMessage) (Editable, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return Editable{}, nil
	}
	var doc Node
	if json.Unmarshal(raw, &doc) != nil {
		return Editable{}, fmt.Errorf("unreadable document")
	}
	raws := childRaws(raw)
	if len(raws) != len(doc.Content) {
		return Editable{}, fmt.Errorf("unreadable document")
	}
	var ed Editable
	var b strings.Builder
	vocab := vocabulary(raw)
	editBlocks(&b, doc.Content, raws, &ed.Kept, vocab)
	ed.Kept = append(ed.Kept, vocab...)
	ed.Markdown = strings.TrimSpace(b.String())
	// The whole must come back as it was, placeholders and all.
	back, _ := json.Marshal(FromMarkdownKept(ed.Markdown, ed.Kept))
	var again Node
	_ = json.Unmarshal(back, &again)
	if canon(doc) != canon(again) {
		return Editable{}, fmt.Errorf("the document has text markdown would change (like * or `)")
	}
	return ed, nil
}

// editBlocks writes nodes as markdown to edit. A block markdown can't
// keep stands as a placeholder line, raws[i] appended to kept; a
// container of such blocks edits as its content, the node kept.
func editBlocks(b *strings.Builder, nodes []Node, raws []json.RawMessage, kept *[]json.RawMessage, vocab []json.RawMessage) {
	for i, n := range nodes {
		if editableBlock(n, vocab) {
			writeBlock(b, escapeTexts(n), "")
			continue
		}
		had := len(*kept)
		// sub's ⟦N⟧ point into kept, the vocabulary after it as on save.
		if sub := keepInlines(n, kept); editableWith(n, sub, append(slices.Clone(*kept), vocab...)) {
			writeBlock(b, escapeTexts(sub), "")
			continue
		}
		*kept = (*kept)[:had]
		if md, ok := keptTable(n, raws[i], kept, vocab); ok {
			b.WriteString(md)
			continue
		}
		inner := childRaws(raws[i])
		if slices.Contains(containerTypes, n.Type) && len(n.Content) > 0 && len(inner) == len(n.Content) {
			*kept = append(*kept, shell(raws[i]))
			fmt.Fprintf(b, "<!-- block:%d %s -->\n\n", len(*kept), blockLabel(n.Type))
			editBlocks(b, n.Content, inner, kept, vocab)
			b.WriteString(blockClose + "\n\n")
			continue
		}
		*kept = append(*kept, raws[i])
		fmt.Fprintf(b, "<!-- keep:%d %s: move or delete this line -->\n\n", len(*kept), blockName(n))
	}
}

// keptTable is table n, whose layout markdown can't write (a number
// column, column widths, a width), as a pipe table under a marker line,
// <!-- table:N numbered, column widths -->, raw appended to kept: on save
// the table takes its attributes back, and its widths while it has as many
// columns (see shapeTable). ok is false, kept as it was, when the table
// doesn't come back as it was even so.
func keptTable(n Node, raw json.RawMessage, kept *[]json.RawMessage, vocab []json.RawMessage) (string, bool) {
	if n.Type != "table" {
		return "", false
	}
	label := tableLabel(n)
	if label == "" {
		return "", false
	}
	had := len(*kept)
	*kept = append(*kept, raw)
	plain := plainTable(n)
	for _, sub := range []Node{plain, keepInlines(plain, kept)} {
		var b strings.Builder
		fmt.Fprintf(&b, "<!-- table:%d %s -->\n", had+1, label)
		writeBlock(&b, escapeTexts(sub), "")
		if unsupported(sub) == "" && roundTrips(n, b.String(), append(slices.Clone(*kept), vocab...)) {
			return b.String(), true
		}
	}
	*kept = (*kept)[:had]
	return "", false
}

// tableLabel names what of table n's layout markdown can't write; "" for
// none.
func tableLabel(n Node) string {
	var what []string
	if tableAttrs(n, "isNumberColumnEnabled") != "" {
		what = append(what, "numbered")
	}
	if slices.ContainsFunc(n.Content, func(row Node) bool {
		return slices.ContainsFunc(row.Content, func(c Node) bool { return tableAttrs(c, "colwidth") != "" })
	}) {
		what = append(what, "column widths")
	}
	if tableAttrs(n, "layout", "width", "displayMode") != "" {
		what = append(what, "layout")
	}
	return strings.Join(what, ", ")
}

// plainTable is table n without the layout tableLabel names.
func plainTable(n Node) Node {
	out := n
	out.Attrs = nil
	out.Content = slices.Clone(n.Content)
	for r, row := range out.Content {
		row.Content = slices.Clone(row.Content)
		for c, cell := range row.Content {
			cell.Attrs = maps.Clone(cell.Attrs)
			delete(cell.Attrs, "colwidth")
			row.Content[c] = cell
		}
		out.Content[r] = row
	}
	return out
}

// shapeTable gives table, read from markdown, the layout of was, the table
// it was kept as: its attributes, and its first row's column widths while
// it has as many columns.
func shapeTable(table map[string]any, was json.RawMessage) {
	var old struct {
		Attrs   map[string]any `json:"attrs"`
		Content []struct {
			Content []struct {
				Attrs map[string]any `json:"attrs"`
			} `json:"content"`
		} `json:"content"`
	}
	if json.Unmarshal(was, &old) != nil {
		return
	}
	if old.Attrs != nil {
		table["attrs"] = old.Attrs
	}
	rows, _ := table["content"].([]any)
	if len(old.Content) == 0 || len(rows) == 0 || len(rows[0].(map[string]any)["content"].([]any)) != len(old.Content[0].Content) {
		return
	}
	for _, row := range rows {
		for c, cell := range row.(map[string]any)["content"].([]any) {
			w, ok := old.Content[0].Content[c].Attrs["colwidth"]
			if !ok {
				continue
			}
			cell := cell.(map[string]any)
			attrs, _ := cell["attrs"].(map[string]any)
			if attrs == nil {
				attrs = map[string]any{}
				cell["attrs"] = attrs
			}
			attrs["colwidth"] = w
		}
	}
}

// vocabulary is the document's mentions and emoji, one of each: kept
// with the markdown, they turn "@Name" and ":name:" back into the people
// and emoji they were (see FromMarkdownKept). A mention picked while
// editing is added to them the same way.
func vocabulary(raw json.RawMessage) []json.RawMessage {
	var out []json.RawMessage
	seen := map[string]bool{}
	var walk func(json.RawMessage)
	walk = func(r json.RawMessage) {
		var n struct {
			Type    string            `json:"type"`
			Attrs   map[string]any    `json:"attrs"`
			Content []json.RawMessage `json:"content"`
		}
		if json.Unmarshal(r, &n) != nil {
			return
		}
		key := ""
		switch n.Type {
		case "mention":
			id, _ := n.Attrs["id"].(string)
			text, _ := n.Attrs["text"].(string)
			key = "@" + id + text
		case "emoji":
			short, _ := n.Attrs["shortName"].(string)
			key = short
		}
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, InlineNode(n.Type, n.Attrs))
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(raw)
	return out
}

// childRaws is a node's content, each child as its own JSON.
func childRaws(raw json.RawMessage) []json.RawMessage {
	var n struct {
		Content []json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(raw, &n)
	return n.Content
}

// shell is a node's JSON without its content.
func shell(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	delete(m, "content")
	out, _ := json.Marshal(m)
	return out
}

// blockLabel names a kept container in its marker line.
func blockLabel(typ string) string {
	switch typ {
	case "bodiedSyncBlock":
		return "synced block"
	case "layoutSection":
		return "columns"
	case "layoutColumn":
		return "column"
	case "bodiedExtension":
		return "macro"
	case "panel":
		return "custom panel"
	}
	return typ
}

// keepInlines is n with its unmarked leaf inline nodes (mentions, emoji,
// dates…) as placeholder text, each appended to kept.
func keepInlines(n Node, kept *[]json.RawMessage) Node {
	if len(n.Content) == 0 || n.Type == "codeBlock" {
		return n
	}
	out := n
	out.Content = make([]Node, len(n.Content))
	for i, c := range n.Content {
		if !slices.Contains(inlineKeepTypes, c.Type) || len(c.Content) > 0 || len(c.Marks) > 0 {
			out.Content[i] = keepInlines(c, kept)
			continue
		}
		raw, _ := json.Marshal(map[string]any{"type": c.Type, "attrs": c.Attrs})
		*kept = append(*kept, raw)
		out.Content[i] = Node{Type: "text", Text: fmt.Sprintf("⟦%d %s⟧", len(*kept), inlineLabel(c))}
	}
	return out
}

// inlineLabel is what an inline placeholder shows: the mention's name, the
// emoji, the link; stripped of markdown so the text round trips.
func inlineLabel(n Node) string {
	label := n.Type
	for _, k := range []string{"text", "shortName", "url", "timestamp"} {
		if v, ok := n.Attrs[k].(string); ok && v != "" {
			label = v
			break
		}
	}
	if n.Type == "date" {
		if ms, err := strconv.ParseInt(label, 10, 64); err == nil {
			label = time.UnixMilli(ms).UTC().Format(time.DateOnly)
		}
	}
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("*~`[]()⟦⟧\n", r) {
			return -1
		}
		return r
	}, label)
}

// restoreInlines puts kept inline nodes back for their placeholders; one
// numbering nothing inline stays text.
func restoreInlines(doc map[string]any, kept []json.RawMessage) {
	if len(kept) == 0 {
		return
	}
	var split func(string) []any
	split = func(text string) []any {
		for _, m := range keepInline.FindAllStringSubmatchIndex(text, -1) {
			n, _ := strconv.Atoi(text[m[2]:m[3]])
			if n < 1 || n > len(kept) {
				continue
			}
			var node struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(kept[n-1], &node) != nil || !slices.Contains(inlineKeepTypes, node.Type) {
				continue
			}
			var out []any
			if m[0] > 0 {
				out = append(out, map[string]any{"type": "text", "text": text[:m[0]]})
			}
			out = append(out, kept[n-1])
			if rest := text[m[1]:]; rest != "" {
				out = append(out, split(rest)...)
			}
			return out
		}
		return []any{map[string]any{"type": "text", "text": text}}
	}
	splitTexts(doc, split)
}

// editableBlock reports whether a top-level block survives markdown and
// back unchanged.
func editableBlock(n Node, vocab []json.RawMessage) bool {
	if unsupported(n) != "" {
		return false
	}
	var b strings.Builder
	writeBlock(&b, escapeTexts(n), "")
	return roundTrips(n, b.String(), vocab)
}

// editableWith: sub, n with inline placeholders, written as markdown and
// read back with list (the kept nodes they name, then the vocabulary) is n.
func editableWith(n, sub Node, list []json.RawMessage) bool {
	if unsupported(sub) != "" {
		return false
	}
	var b strings.Builder
	writeBlock(&b, escapeTexts(sub), "")
	return roundTrips(n, b.String(), list)
}

// roundTrips reports whether md, read back with kept, is block n.
func roundTrips(n Node, md string, kept []json.RawMessage) bool {
	back, _ := json.Marshal(FromMarkdownKept(md, kept))
	var again Node
	_ = json.Unmarshal(back, &again)
	return canon(Node{Type: "doc", Content: []Node{n}}) == canon(again)
}

// escapeTexts is n with a backslash before each character of its text
// that markdown would read as markup: *, ~, `, [, \ and a tag's < anywhere,
// and what would start a block (#, >, -, +, <, |, 1.) at a line's start. Text a comment
// posted as plain words ("**not bold**") so edits as it was. Code keeps
// its text as is.
func escapeTexts(n Node) Node {
	if n.Type == "codeBlock" || len(n.Content) == 0 {
		return n
	}
	out := n
	out.Content = make([]Node, len(n.Content))
	start := true // at a line's start: the block's, or after a hard break
	for i, c := range n.Content {
		switch {
		case c.Type == "text" && !slices.ContainsFunc(c.Marks, func(mk Mark) bool { return mk.Type == "code" }):
			c.Text = escapeMD(c.Text, start)
		case c.Type != "text":
			c = escapeTexts(c)
		}
		out.Content[i] = c
		start = c.Type == "hardBreak" || (start && c.Type == "text" && c.Text == "")
	}
	return out
}

// mdBlockStart finds what would make a line a heading, quote, list or keep
// placeholder.
var mdBlockStart = regexp.MustCompile(`^(#|>|-|\+|<|\||[0-9]+\.)`)

// mdTagStart is an inline tag parseInline reads, or a table cell (<br>), at a
// string's start.
var mdTagStart = regexp.MustCompile(`^(?:</?(?:u|sub|sup|span|status|date)[\s>]|<br>|<https?://)`)

// escapeMD escapes s's markup characters; start is whether it begins a
// line.
func escapeMD(s string, start bool) string {
	var b strings.Builder
	if m := mdBlockStart.FindString(s); start && m != "" {
		b.WriteString(m[:len(m)-1] + "\\" + m[len(m)-1:])
		s = s[len(m):]
	}
	for i, r := range s {
		atName := r == '@' && (i == 0 || !isWordByte(s[i-1])) && i+1 < len(s) && unicode.IsLetter(rune(s[i+1]))
		if strings.ContainsRune("\\*~`[", r) || r == '<' && mdTagStart.MatchString(s[i:]) || atName {
			b.WriteByte('\\')
		}
		if _, _, ok := emojiAt(s, i); ok { // a typed shortcode stays text
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// blockName says what a kept block is: "table", "paragraph with a mention".
func blockName(n Node) string {
	if what := unsupported(Node{Type: "doc", Content: n.Content}); what != "" && slices.Contains(editableBlocks, n.Type) {
		return n.Type + " with " + what
	}
	return n.Type
}

// unsupported names the first node or mark outside the editable set.
func unsupported(n Node) string {
	if !slices.Contains(editableBlocks, n.Type) {
		return "a " + n.Type
	}
	switch n.Type {
	case "panel":
		typ, _ := n.Attrs["panelType"].(string)
		if !slices.Contains(panelTypes, typ) || n.Attrs["panelIcon"] != nil || n.Attrs["panelColor"] != nil {
			return "a custom panel"
		}
	case "expand":
		if title, _ := n.Attrs["title"].(string); strings.Contains(title, "-->") || strings.Contains(title, "\n") {
			return "an expand title markdown can't hold"
		}
	case "decisionItem":
		if n.Attrs["state"] != "DECIDED" {
			return "an undecided decision"
		}
	case "mention":
		if text, _ := n.Attrs["text"].(string); strings.TrimPrefix(text, "@") == "" {
			return "a mention"
		}
	case "status":
		if c, _ := n.Attrs["color"].(string); !statusColor.MatchString(c) {
			return "a status"
		}
	case "date":
		if _, ok := millis(n.Attrs["timestamp"]); !ok {
			return "a date"
		}
	case "inlineCard":
		if u, _ := n.Attrs["url"].(string); u == "" {
			return "a smart link"
		}
	case "blockCard":
		if u, _ := n.Attrs["url"].(string); u == "" || n.Attrs["datasource"] != nil {
			return "a card with a view"
		}
	case "table":
		if what := tableUnsupported(n); what != "" {
			return what
		}
	}
	for _, mk := range n.Marks {
		if !slices.Contains(editableMarks, mk.Type) {
			return mk.Type + " text"
		}
	}
	for _, c := range n.Content {
		if what := unsupported(c); what != "" {
			return what
		}
	}
	return ""
}

// tableUnsupported names what a pipe table can't hold of table n: a
// number column, colours, merged cells, a cell with more than paragraphs.
func tableUnsupported(n Node) string {
	if n.Attrs["isNumberColumnEnabled"] == true {
		return "a numbered table"
	}
	if len(n.Content) == 0 {
		return "an empty table"
	}
	cols := len(n.Content[0].Content)
	if cols == 0 {
		return "an empty table"
	}
	for _, row := range n.Content {
		if len(row.Content) != cols {
			return "a table with uneven rows"
		}
		for _, cell := range row.Content {
			if bg, _ := cell.Attrs["background"].(string); bg != "" && !cssColor.MatchString(bg) {
				return "a coloured table"
			}
			for _, k := range []string{"colspan", "rowspan"} {
				if v, ok := cell.Attrs[k].(float64); ok && v > 1 {
					return "a table with merged cells"
				}
			}
			for _, c := range cell.Content {
				if c.Type != "paragraph" {
					return "a table cell with more than text"
				}
			}
		}
	}
	return ""
}

// canon is a node as the round trip must keep it: types, the attributes
// markdown carries, and text runs with their marks, adjacent runs merged.
func canon(n Node) string {
	var b strings.Builder
	b.WriteString(n.Type)
	switch n.Type {
	case "heading":
		level, _ := n.Attrs["level"].(float64)
		b.WriteString(strconv.Itoa(int(level)))
	case "codeBlock":
		lang, _ := n.Attrs["language"].(string)
		b.WriteString(":" + lang)
	case "panel":
		typ, _ := n.Attrs["panelType"].(string)
		b.WriteString(":" + typ)
	case "emoji":
		short, _ := n.Attrs["shortName"].(string)
		b.WriteString(short)
	case "orderedList":
		b.WriteString(strconv.Itoa(listOrder(n)))
	case "taskItem", "decisionItem":
		state, _ := n.Attrs["state"].(string)
		b.WriteString(":" + state)
	case "expand":
		title, _ := n.Attrs["title"].(string)
		b.WriteString(":" + strconv.Quote(title))
	case "mention":
		id, _ := n.Attrs["id"].(string)
		b.WriteString(":" + id)
	case "status", "date", "inlineCard": // as written: a status upper case unless mixed
		b.WriteString(":" + strconv.Quote(inline([]Node{n})))
	case "blockCard":
		u, _ := n.Attrs["url"].(string)
		b.WriteString(":" + mdHref(u))
	case "tableCell", "tableHeader":
		bg, _ := n.Attrs["background"].(string)
		b.WriteString(":" + strings.ToLower(bg))
		b.WriteString(tableAttrs(n, "colwidth", "colspan", "rowspan"))
	case "table":
		b.WriteString(tableAttrs(n, "layout", "width", "isNumberColumnEnabled", "displayMode"))
	}
	b.WriteString("(")
	content := n.Content
	if slices.Contains([]string{"paragraph", "heading", "taskItem", "decisionItem"}, n.Type) {
		content = trimEnds(content)
	}
	var run, runMarks string
	flush := func() {
		if run != "" {
			b.WriteString(strconv.Quote(run) + runMarks + ",")
		}
		run, runMarks = "", ""
	}
	for _, c := range content {
		if c.Type == "paragraph" && len(trimEnds(c.Content)) == 0 {
			continue // an empty paragraph: markdown has none, Jira shows a gap
		}
		if c.Type != "text" {
			flush()
			b.WriteString(canon(c) + ",")
			continue
		}
		code := slices.ContainsFunc(c.Marks, func(mk Mark) bool { return mk.Type == "code" })
		if run != "" && strings.TrimSpace(c.Text) == "" && !code {
			run += c.Text // marks on spaces write as none; they show as none
			continue
		}
		var marks []string
		for _, mk := range c.Marks {
			m := mk.Type
			if href, ok := mk.Attrs["href"].(string); ok && mk.Type == "link" {
				m += "=" + mdHref(href)
				if title, _ := mk.Attrs["title"].(string); title != "" {
					m += " title=" + strconv.Quote(title) // markdown writes none: such a link is kept
				}
			} else {
				for _, k := range slices.Sorted(maps.Keys(mk.Attrs)) {
					m += fmt.Sprintf(" %s=%v", k, mk.Attrs[k])
				}
			}
			marks = append(marks, m)
		}
		slices.Sort(marks)
		ms := "[" + strings.Join(marks, ";") + "]"
		if strings.TrimSpace(c.Text) == "" && !code {
			ms = "[]"
		}
		if ms != runMarks {
			flush()
			runMarks = ms
		}
		run += c.Text
	}
	flush()
	b.WriteString(")")
	return b.String()
}

// trimEnds is a text block's content without the spaces and line breaks
// that begin and end it: markdown drops them, and Jira shows none.
func trimEnds(content []Node) []Node {
	out := slices.Clone(content)
	for len(out) > 0 {
		switch f := &out[0]; {
		case f.Type == "hardBreak" || f.Type == "text" && strings.TrimLeft(f.Text, " ") == "":
			out = out[1:]
			continue
		case f.Type == "text":
			f.Text = strings.TrimLeft(f.Text, " ")
		}
		break
	}
	for len(out) > 0 {
		switch l := &out[len(out)-1]; {
		case l.Type == "hardBreak" || l.Type == "text" && strings.TrimRight(l.Text, " ") == "":
			out = out[:len(out)-1]
			continue
		case l.Type == "text":
			l.Text = strings.TrimRight(l.Text, " ")
		}
		break
	}
	return out
}

// tableAttrs are a table's or cell's layout attributes markdown can't
// write, those away from what Jira's editor writes by default (layout
// center or default at 760px, numbers off, cells one wide): a table with
// them is kept whole rather than saved without them.
func tableAttrs(n Node, names ...string) string {
	var b strings.Builder
	for _, k := range names {
		v, ok := n.Attrs[k]
		if !ok || v == nil {
			continue
		}
		plain := false
		switch k {
		case "layout":
			plain = v == "" || v == "default" || v == "center"
		case "width":
			plain = v == float64(760)
		case "isNumberColumnEnabled":
			plain = v == false
		case "displayMode":
			plain = v == "" || v == "default"
		case "colspan", "rowspan":
			plain = v == float64(1)
		}
		if !plain {
			fmt.Fprintf(&b, " %s=%v", k, v)
		}
	}
	return b.String()
}
