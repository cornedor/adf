package adf

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cornedor/emoji"
)

// ToMarkdown is an ADF document as markdown to read. Anything unrecognised
// degrades to its text rather than vanishing. An empty or unreadable document
// yields "". A picture's target is a placeholder: see ReplaceMedia.
func ToMarkdown(raw json.RawMessage) string { return ToMarkdownWithFiles(raw, nil) }

// ToMarkdownWithFiles is ToMarkdown with each inline file as files links it, by
// media id; the rest stay _[file]_.
func ToMarkdownWithFiles(raw json.RawMessage, files map[string]string) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var doc Node
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	var b strings.Builder
	writeBlocks(&b, doc.Content, "")
	md := strings.TrimSpace(b.String())
	if !strings.Contains(md, "]("+fileRef) {
		return md
	}
	return fileRe.ReplaceAllStringFunc(md, func(s string) string {
		return cmp.Or(files[fileRe.FindStringSubmatch(s)[1]], "_[file]_")
	})
}

// fileRef is the placeholder target inline writes for an inline file, its
// media id after; ToMarkdownWithFiles swaps it for the file's link.
const fileRef = "inline-file:"

var fileRe = regexp.MustCompile(`\[file\]\(` + fileRef + `([^)\s]+)\)`)

// writeBlocks renders a slice of block-level nodes, each separated by a blank
// line. indent is the running left margin for nested list items.
func writeBlocks(b *strings.Builder, nodes []Node, indent string) {
	for _, n := range nodes {
		writeBlock(b, n, indent)
	}
}

func writeBlock(b *strings.Builder, n Node, indent string) {
	switch n.Type {
	case "paragraph":
		if line := strings.Trim(inline(n.Content), "\n"); strings.TrimSpace(line) != "" {
			b.WriteString(indent + line + "\n\n")
		}
	case "heading":
		level := 2
		if v, ok := n.Attrs["level"].(float64); ok && v >= 1 && v <= 6 {
			level = int(v)
		}
		b.WriteString(strings.Repeat("#", level) + " " + inline(n.Content) + "\n\n")
	case "bulletList":
		// attrs.lanewayTree is not Atlassian's: laneway's own servers mark a
		// page tree with it. The list goes between tree markers, which
		// web/js/md.js draws collapsible.
		tree, isTree := n.Attrs["lanewayTree"].(map[string]any)
		if isTree {
			b.WriteString(indent + treeOpen(tree) + "\n\n")
		}
		writeList(b, n.Content, indent, "- ")
		if isTree {
			b.WriteString(indent + treeClose + "\n\n")
		}
	case "orderedList":
		writeOrderedList(b, n.Content, indent, listOrder(n))
	case "codeBlock":
		lang, _ := n.Attrs["language"].(string)
		b.WriteString("```" + lang + "\n" + codeText(n.Content) + "\n```\n\n")
	case "blockquote":
		var inner strings.Builder
		writeBlocks(&inner, n.Content, "")
		for _, line := range strings.Split(strings.TrimRight(inner.String(), "\n"), "\n") {
			b.WriteString("> " + line + "\n")
		}
		b.WriteString("\n")
	case "rule":
		b.WriteString("---\n\n")
	case "table":
		writeTable(b, n)
	case "taskList":
		writeTaskList(b, n.Content, indent)
		if indent == "" {
			b.WriteString("\n")
		}
	case "decisionList":
		for _, item := range n.Content {
			b.WriteString(indent + "<> " + inline(item.Content) + "\n")
		}
		if indent == "" {
			b.WriteString("\n")
		}
	case "panel":
		typ, _ := n.Attrs["panelType"].(string)
		if !panelOpen.MatchString("<!-- panel:" + typ + " -->") {
			writeBlocks(b, n.Content, indent)
			break
		}
		b.WriteString("<!-- panel:" + typ + " -->\n\n")
		writeBlocks(b, n.Content, "")
		b.WriteString(panelClose + "\n\n")
	case "expand", "nestedExpand":
		open := "<!-- expand -->"
		if title, _ := n.Attrs["title"].(string); title != "" {
			open = "<!-- expand: " + title + " -->"
		}
		b.WriteString(open + "\n\n")
		writeBlocks(b, n.Content, "")
		b.WriteString(expandClose + "\n\n")
	case "blockCard", "embedCard":
		if href, ok := n.Attrs["url"].(string); ok {
			b.WriteString(indent + "<!-- card: " + mdHref(href) + " -->\n\n")
		}
	case "extension", "bodiedExtension":
		// A macro (Confluence's, mostly): named where it stood, its body after.
		name, _ := n.Attrs["extensionKey"].(string)
		b.WriteString(indent + "_[" + cmp.Or(name, "macro") + " macro]_\n\n")
		writeBlocks(b, n.Content, indent)
	case "mediaGroup", "mediaSingle":
		// Each media names its file in alt and its media file in id;
		// ReplaceMedia resolves them to an attachment. A
		// picture's size and place ride in the title: "320px wrap-left".
		title := ""
		if n.Type == "mediaSingle" {
			title = mediaTitle(n.Attrs)
		}
		wrote := false
		for _, c := range n.Content {
			if c.Type != "media" {
				continue
			}
			alt, _ := c.Attrs["alt"].(string)
			ref := MediaRef
			if id, _ := c.Attrs["id"].(string); mediaIDRe.MatchString(id) {
				ref += "#" + id
			} else if alt == "" {
				continue
			}
			b.WriteString(indent + "![" + EscapeAlt(alt) + "](" + ref + title + ")\n\n")
			wrote = true
		}
		if !wrote {
			b.WriteString(indent + "_[attachment]_\n\n")
		}
		for _, c := range n.Content {
			if cap := strings.TrimSpace(inline(c.Content)); c.Type == "caption" && cap != "" {
				b.WriteString(indent + "_" + cap + "_\n\n") // the image's caption, under it
			}
		}
	case "layoutSection":
		// Confluence's columns: each between column markers, its width (a
		// percentage) in its own. web/js/md.js lays them out side by side.
		b.WriteString(indent + "<!-- layout -->\n\n")
		writeBlocks(b, n.Content, indent)
		b.WriteString(indent + layoutClose + "\n\n")
	case "layoutColumn":
		open := "<!-- column -->"
		if w, ok := n.Attrs["width"].(float64); ok && w > 0 && w <= 100 {
			open = "<!-- column: " + strconv.FormatFloat(w, 'f', -1, 64) + " -->"
		}
		b.WriteString(indent + open + "\n\n")
		writeBlocks(b, n.Content, indent)
		b.WriteString(indent + columnClose + "\n\n")
	default:
		// Unknown block: recurse so nested text isn't lost.
		if len(n.Content) > 0 {
			writeBlocks(b, n.Content, indent)
		}
	}
}

// writeList renders bullet list items, recursing into nested lists with a
// deeper indent.
func writeList(b *strings.Builder, items []Node, indent, marker string) {
	for _, item := range items {
		writeListItem(b, item, indent, marker)
	}
	// A blank line after the list only when at the top level, so nested lists
	// stay attached to their parent item.
	if indent == "" {
		b.WriteString("\n")
	}
}

func writeOrderedList(b *strings.Builder, items []Node, indent string, order int) {
	for i, item := range items {
		writeListItem(b, item, indent, strconv.Itoa(order+i)+". ")
	}
	if indent == "" {
		b.WriteString("\n")
	}
}

// listOrder is the number an ordered list starts at.
func listOrder(n Node) int {
	if o, ok := n.Attrs["order"].(float64); ok && o >= 0 {
		return int(o)
	}
	return 1
}

// writeTaskList renders task items as "- [ ] " / "- [x] " lines, a nested
// task list one step deeper.
func writeTaskList(b *strings.Builder, items []Node, indent string) {
	for _, it := range items {
		switch it.Type {
		case "taskItem", "blockTaskItem": // the second holds blocks, here on one line
			box := "[ ]"
			if it.Attrs["state"] == "DONE" {
				box = "[x]"
			}
			text := inline(it.Content)
			if it.Type == "blockTaskItem" {
				text = flatText(it.Content)
			}
			b.WriteString(indent + "- " + box + " " + text + "\n")
		case "taskList":
			writeTaskList(b, it.Content, indent+"  ")
		default:
			if text := flatText([]Node{it}); text != "" {
				b.WriteString(indent + "- " + text + "\n")
			}
		}
	}
}

// writeTable renders a table as a GFM pipe table. A table without a header
// row gets an empty one, which GFM requires. What a pipe table can't hold
// (a list in a cell, a merged cell) reads flattened.
func writeTable(b *strings.Builder, n Node) {
	cols := 0
	for _, row := range n.Content {
		cols = max(cols, len(row.Content))
	}
	if cols == 0 {
		return
	}
	rows := n.Content
	line := func(cells []string) {
		for len(cells) < cols {
			cells = append(cells, "")
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	if headerRow(n) {
		line(cellTexts(rows[0], true))
		rows = rows[1:]
	} else {
		line(nil)
	}
	line(slices.Repeat([]string{"---"}, cols))
	for _, row := range rows {
		line(cellTexts(row, false))
	}
	b.WriteString("\n")
}

// headerRow reports whether a table's first row is all header cells.
func headerRow(table Node) bool {
	return len(table.Content) > 0 && len(table.Content[0].Content) > 0 &&
		!slices.ContainsFunc(table.Content[0].Content, func(c Node) bool { return c.Type != "tableHeader" })
}

// cellTexts is a row's cells as one line each, pipes escaped. A cell's
// background leads it as <!-- bg:#rrggbb -->, a header cell off the
// header row as <!-- th -->.
func cellTexts(row Node, header bool) []string {
	var out []string
	for _, cell := range row.Content {
		text := strings.ReplaceAll(cellText(cell.Content), "|", `\|`)
		if cell.Type == "tableHeader" && !header {
			text = "<!-- th --> " + text
		}
		if bg, _ := cell.Attrs["background"].(string); cssColor.MatchString(bg) {
			text = "<!-- bg:" + bg + " --> " + text
		}
		out = append(out, strings.TrimSpace(text))
	}
	return out
}

// statusColor is a status lozenge's colour name.
var statusColor = regexp.MustCompile(`^(neutral|purple|blue|red|yellow|green)$`)

// cssColor is a colour a <span style> carries: #rgb or #rrggbb.
var cssColor = regexp.MustCompile(`^#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?$`)

// cellText writes a cell's blocks on one line: a line break as <br>, the
// next paragraph after <br><br>; what else a cell holds flattened.
func cellText(nodes []Node) string {
	var parts []string
	for _, n := range nodes {
		s := flatText([]Node{n})
		switch n.Type {
		case "paragraph":
			s = strings.ReplaceAll(strings.Trim(inline(n.Content), " \n"), "\n", "<br>")
		case "codeBlock": // its lines kept, each as code
			s = codeCell(n)
		}
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "<br><br>")
}

// codeCell is a code block in a table cell: each line inline code, joined
// by <br>.
func codeCell(n Node) string {
	var text strings.Builder
	for _, c := range n.Content {
		text.WriteString(c.Text)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(text.String(), "\n"), "\n") {
		if strings.TrimSpace(l) == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, codeSpan(l))
	}
	return strings.Join(lines, "<br>")
}

// codeSpan is one line as inline code, whatever backticks are in it.
func codeSpan(l string) string {
	fence := "`"
	for strings.Contains(l, fence) {
		fence += "`"
	}
	pad := ""
	if strings.HasPrefix(l, "`") || strings.HasSuffix(l, "`") {
		pad = " "
	}
	return fence + pad + l + pad + fence
}

// flatText flattens blocks onto one line.
func flatText(nodes []Node) string {
	var parts []string
	for _, n := range nodes {
		var s string
		switch n.Type {
		case "paragraph", "heading", "taskItem", "decisionItem":
			s = inline(n.Content)
		case "text":
			s = n.Text
		case "codeBlock":
			s = "`" + codeText(n.Content) + "`"
		default:
			s = flatText(n.Content)
		}
		if s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// CellLines is a table cell's text split on its unescaped <br>s; an empty
// line between two starts a paragraph.
func CellLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case strings.HasPrefix(s[i:], "<br>"):
			out = append(out, s[start:i])
			i += len("<br>") - 1
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// writeListItem renders one listItem: its first paragraph on the marker line,
// then any nested lists indented beneath it.
func writeListItem(b *strings.Builder, item Node, indent, marker string) {
	for i, child := range item.Content {
		switch {
		case child.Type == "paragraph" && i == 0:
			b.WriteString(indent + marker + inline(child.Content) + "\n")
		case child.Type == "bulletList":
			writeList(b, child.Content, indent+"  ", "- ")
		case child.Type == "orderedList":
			writeOrderedList(b, child.Content, indent+"  ", listOrder(child))
		case child.Type == "paragraph":
			b.WriteString(indent + strings.Repeat(" ", len(marker)) + inline(child.Content) + "\n")
		default:
			writeBlock(b, child, indent+"  ")
		}
	}
}

// codeText concatenates the raw text of a code block's children, ignoring marks
// (code is already verbatim).
func codeText(nodes []Node) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == "hardBreak" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(n.Text)
	}
	return b.String()
}

// inline renders a run of inline nodes (the children of a paragraph/heading)
// into a single markdown line.
func inline(nodes []Node) string {
	var b strings.Builder
	for _, n := range mergeTexts(nodes) {
		switch n.Type {
		case "text":
			b.WriteString(applyMarks(n.Text, n.Marks))
		case "hardBreak":
			b.WriteString("\n")
		case "mention":
			if name, ok := n.Attrs["text"].(string); ok {
				b.WriteString("@" + strings.TrimPrefix(name, "@"))
			}
		case "emoji":
			b.WriteString(emojiText(n))
		case "mediaInline": // a file in the line: its media id, which ToMarkdownWithFiles names
			if id, _ := n.Attrs["id"].(string); id != "" {
				b.WriteString("[file](" + fileRef + id + ")")
			} else {
				b.WriteString("_[file]_")
			}
		case "inlineExtension": // a macro in the line
			name, _ := n.Attrs["extensionKey"].(string)
			b.WriteString("_[" + cmp.Or(name, "macro") + " macro]_")
		case "inlineCard": // <https://…>, a smart link
			if href, ok := n.Attrs["url"].(string); ok {
				b.WriteString("<" + mdHref(href) + ">")
			}
		case "date": // attrs.timestamp: ms since the epoch, a UTC midnight
			if ms, ok := millis(n.Attrs["timestamp"]); ok {
				b.WriteString("<date>" + time.UnixMilli(ms).UTC().Format("2006-01-02") + "</date>")
			}
		case "status": // <status color="green">DONE</status>, as a renderer draws it
			if txt, ok := n.Attrs["text"].(string); ok && txt != "" {
				if n.Attrs["style"] != "mixedCase" {
					txt = strings.ToUpper(txt)
				}
				color, _ := n.Attrs["color"].(string)
				if !statusColor.MatchString(color) {
					color = "neutral"
				}
				b.WriteString(`<status color="` + color + `">` + txt + "</status>")
			}
		default:
			if len(n.Content) > 0 {
				b.WriteString(inline(n.Content))
			}
		}
	}
	return b.String()
}

// mergeTexts joins adjacent text nodes carrying the same marks, so
// "**a b**" writes as one span rather than "**a** **b**".
func mergeTexts(nodes []Node) []Node {
	var out []Node
	for _, n := range nodes {
		if l := len(out) - 1; l >= 0 && n.Type == "text" && out[l].Type == "text" && sameMarks(out[l].Marks, n.Marks) {
			out[l].Text += n.Text
			continue
		}
		out = append(out, n)
	}
	return out
}

func sameMarks(a, b []Mark) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// millis reads a date node's timestamp: a string by the spec, a number
// from some clients.
func millis(v any) (int64, bool) {
	switch t := v.(type) {
	case string:
		ms, err := strconv.ParseInt(t, 10, 64)
		return ms, err == nil
	case float64:
		return int64(t), true
	}
	return 0, false
}

// applyMarks wraps text in the markdown for each of its marks. A link mark wraps
// last so the visible text keeps its other styling inside the [..](..).
func applyMarks(text string, marks []Mark) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	var href, title string
	marks = slices.Clone(marks) // in one order, whatever order Jira keeps them in
	slices.SortStableFunc(marks, func(a, b Mark) int { return markRank(a.Type) - markRank(b.Type) })
	for _, mk := range marks {
		switch mk.Type {
		case "strong":
			text = "**" + text + "**"
		case "em":
			text = "*" + text + "*"
		case "code":
			text = "`" + text + "`"
		case "strike":
			text = "~~" + text + "~~"
		case "underline":
			text = "<u>" + text + "</u>"
		case "subsup":
			if t, _ := mk.Attrs["type"].(string); t == "sub" || t == "sup" {
				text = "<" + t + ">" + text + "</" + t + ">"
			}
		case "textColor", "backgroundColor":
			if c, _ := mk.Attrs["color"].(string); cssColor.MatchString(c) {
				prop := "color"
				if mk.Type == "backgroundColor" {
					prop = "background-color"
				}
				text = `<span style="` + prop + ":" + c + `">` + text + "</span>"
			}
		case "link":
			if h, ok := mk.Attrs["href"].(string); ok {
				href = h
			}
			title, _ = mk.Attrs["title"].(string)
		}
	}
	if href != "" {
		if title != "" && !strings.ContainsAny(title, "\")\n") {
			href = mdHref(href) + ` "` + title + `"` // [text](url "title"); a title it can't hold stays kept
		} else {
			href = mdHref(href)
		}
		text = "[" + text + "](" + href + ")"
	}
	return text
}

// markRank orders marks innermost first as applyMarks writes them.
func markRank(typ string) int {
	return slices.Index([]string{"code", "em", "strong", "strike", "underline", "subsup", "textColor", "backgroundColor", "link"}, typ)
}

// mdHref percent-encodes the characters that end a markdown link's URL early.
var mdHref = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29").Replace

// emojiText is how an emoji node reads: its :shortcode: when the emoji
// table knows it (a renderer draws it, an edit keeps it), else its text,
// the glyph Jira gives a skin tone or a custom emoji.
func emojiText(n Node) string {
	short, _ := n.Attrs["shortName"].(string)
	text, _ := n.Attrs["text"].(string)
	if name := strings.Trim(short, ":"); mdEmoji.MatchString(short) && len(name)+2 == len(short) && emoji.Glyph(name) != "" || text == "" {
		return short
	}
	return text
}

const (
	treeClose   = "<!-- /tree -->"
	layoutClose = "<!-- /layout -->"
	columnClose = "<!-- /column -->"
)

// treeOpen is a tree's marker: <!-- tree: open=2, toggle, search -->, the
// levels shown at first, then expand/collapse all and a filter box when on.
func treeOpen(t map[string]any) string {
	open, _ := t["open"].(float64)
	s := "<!-- tree: open=" + strconv.Itoa(max(int(open), 1))
	if on, _ := t["toggleAll"].(bool); on {
		s += ", toggle"
	}
	if on, _ := t["search"].(bool); on {
		s += ", search"
	}
	return s + " -->"
}
