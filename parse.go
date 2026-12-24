package adf

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cornedor/adf/emoji"
)

// FromMarkdown is md as a document. It reads back what ToMarkdown writes for
// text, but not pictures, columns or macros: to change a document that
// exists, use ToEditable and FromMarkdownKept.
func FromMarkdown(md string) map[string]any { return FromMarkdownKept(md, nil) }

// FromMarkdownKept is FromMarkdown with placeholder lines replaced by the
// kept blocks they number; one numbering none is dropped.
func FromMarkdownKept(md string, kept []json.RawMessage) map[string]any {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	blocks := parseMDBlocks(lines, kept)
	if len(blocks) == 0 {
		blocks = []any{map[string]any{"type": "paragraph", "content": []any{}}}
	}
	doc := map[string]any{"type": "doc", "version": 1, "content": blocks}
	restoreInlines(doc, kept)
	applyVocab(doc, kept)
	stripTexts(doc, escapedAt, "")
	return doc
}

// escapedAt follows an escaped "@" until the vocabulary has passed, so
// "\@Ann" stays text.
const escapedAt = "\uE000"

// applyVocab makes each "@Name" and ":name:" of the kept vocabulary (see
// vocabulary) in unmarked text the mention or emoji it names, a known
// emoji written as its shortcode taking the kept node's attributes too.
func applyVocab(doc map[string]any, kept []json.RawMessage) {
	type word struct {
		text string
		node json.RawMessage
	}
	var words []word
	emojis := map[string]map[string]any{}
	for _, k := range kept {
		var n struct {
			Type  string         `json:"type"`
			Attrs map[string]any `json:"attrs"`
		}
		if json.Unmarshal(k, &n) != nil {
			continue
		}
		switch n.Type {
		case "mention":
			if text, _ := n.Attrs["text"].(string); strings.TrimPrefix(text, "@") != "" {
				words = append(words, word{"@" + strings.TrimPrefix(text, "@"), k})
			}
		case "emoji":
			if short, _ := n.Attrs["shortName"].(string); mdEmoji.MatchString(short) {
				words = append(words, word{short, k})
				emojis[short] = n.Attrs
			}
		}
	}
	if len(words) == 0 {
		return
	}
	slices.SortStableFunc(words, func(a, b word) int { return len(b.text) - len(a.text) })
	var split func(string) []any
	split = func(text string) []any {
		for i := 0; i < len(text); i++ {
			for _, w := range words {
				end := i + len(w.text)
				if !strings.HasPrefix(text[i:], w.text) || i > 0 && isWordByte(text[i-1]) || end < len(text) && isWordByte(text[end]) {
					continue
				}
				var out []any
				if i > 0 {
					out = append(out, map[string]any{"type": "text", "text": text[:i]})
				}
				out = append(out, w.node)
				if end < len(text) {
					out = append(out, split(text[end:])...)
				}
				return out
			}
		}
		return []any{map[string]any{"type": "text", "text": text}}
	}
	splitTexts(doc, split)
	var walk func(any)
	walk = func(v any) {
		node, ok := v.(map[string]any)
		if !ok {
			return
		}
		if attrs, ok := node["attrs"].(map[string]any); ok && node["type"] == "emoji" {
			if short, _ := attrs["shortName"].(string); emojis[short] != nil {
				node["attrs"] = emojis[short]
			}
		}
		content, _ := node["content"].([]any)
		for _, c := range content {
			walk(c)
		}
	}
	walk(doc)
}

// stripTexts replaces old by new in every text under node.
func stripTexts(node map[string]any, old, new string) {
	if t, ok := node["text"].(string); ok {
		node["text"] = strings.ReplaceAll(t, old, new)
	}
	content, _ := node["content"].([]any)
	for _, c := range content {
		if cm, ok := c.(map[string]any); ok {
			stripTexts(cm, old, new)
		}
	}
}

// splitTexts replaces each unmarked text node under node, outside code
// blocks, by split's nodes.
func splitTexts(node map[string]any, split func(string) []any) {
	content, ok := node["content"].([]any)
	if !ok || node["type"] == "codeBlock" {
		return
	}
	var out []any
	for _, c := range content {
		cm, ok := c.(map[string]any)
		if !ok {
			out = append(out, c)
			continue
		}
		if cm["type"] == "text" && cm["marks"] == nil {
			out = append(out, split(cm["text"].(string))...)
			continue
		}
		splitTexts(cm, split)
		out = append(out, cm)
	}
	node["content"] = out
}

var (
	mdHeading  = regexp.MustCompile(`^(#{1,6}) (.*)$`)
	mdBullet   = regexp.MustCompile(`^( *)[-*] (.*)$`)
	mdOrdered  = regexp.MustCompile(`^( *)\d+\. (.*)$`)
	mdTask     = regexp.MustCompile(`^( *)[-*] \[([ xX])\](?: (.*))?$`)
	mdDecision = regexp.MustCompile(`^( *)<>(?: (.*))?$`)
	mdTableSep = regexp.MustCompile(`^\|?(?:\s*:?-+:?\s*\|)*\s*:?-+:?\s*\|?$`)
)

// parseMDBlocks turns lines into block nodes.
func parseMDBlocks(lines []string, kept []json.RawMessage) []any {
	var blocks []any
	for i := 0; i < len(lines); {
		ln := lines[i]
		switch {
		case strings.TrimSpace(ln) == "":
			i++
		case keepLine.MatchString(strings.TrimSpace(ln)):
			n, _ := strconv.Atoi(keepLine.FindStringSubmatch(strings.TrimSpace(ln))[1])
			if n >= 1 && n <= len(kept) {
				blocks = append(blocks, kept[n-1])
			}
			i++
		case panelOpen.MatchString(strings.TrimSpace(ln)):
			typ := panelOpen.FindStringSubmatch(strings.TrimSpace(ln))[1]
			end := containerEnd(lines, i)
			blocks = append(blocks, map[string]any{"type": "panel", "attrs": map[string]any{"panelType": typ}, "content": parseMDBlocks(lines[i+1:end], kept)})
			i = end + 1
		case expandOpen.MatchString(strings.TrimSpace(ln)):
			node := map[string]any{"type": "expand"}
			if title := expandOpen.FindStringSubmatch(strings.TrimSpace(ln))[1]; title != "" {
				node["attrs"] = map[string]any{"title": title}
			}
			end := containerEnd(lines, i)
			node["content"] = parseMDBlocks(lines[i+1:end], kept)
			blocks = append(blocks, node)
			i = end + 1
		case blockOpen.MatchString(strings.TrimSpace(ln)):
			n, _ := strconv.Atoi(blockOpen.FindStringSubmatch(strings.TrimSpace(ln))[1])
			end := containerEnd(lines, i)
			inner := parseMDBlocks(lines[i+1:end], kept)
			var node map[string]any
			if n >= 1 && n <= len(kept) && json.Unmarshal(kept[n-1], &node) == nil && node != nil {
				node["content"] = inner
				blocks = append(blocks, node)
			} else { // its node unknown: the content stands alone
				blocks = append(blocks, inner...)
			}
			i = end + 1
		case closesContainer(strings.TrimSpace(ln)): // one left alone
			i++
		case mdCard.MatchString(strings.TrimSpace(ln)):
			blocks = append(blocks, map[string]any{"type": "blockCard", "attrs": map[string]any{"url": mdCard.FindStringSubmatch(strings.TrimSpace(ln))[1]}})
			i++
		case mdMedia.MatchString(strings.TrimSpace(ln)):
			m := mdMedia.FindStringSubmatch(strings.TrimSpace(ln))
			blocks = append(blocks, map[string]any{"type": "mediaSingle", "attrs": map[string]any{"layout": "center"}, "content": []any{
				map[string]any{"type": "media", "attrs": map[string]any{"type": "file", "id": m[2], "collection": "", "alt": m[1]}}}})
			i++
		case tableShell.MatchString(strings.TrimSpace(ln)):
			n, _ := strconv.Atoi(tableShell.FindStringSubmatch(strings.TrimSpace(ln))[1])
			if i++; !tableAt(lines, i) { // its table gone: the marker goes too
				break
			}
			var node map[string]any
			node, i = parseMDTable(lines, i)
			if n >= 1 && n <= len(kept) {
				shapeTable(node, kept[n-1])
			}
			blocks = append(blocks, node)
		case tableAt(lines, i):
			var node map[string]any
			node, i = parseMDTable(lines, i)
			blocks = append(blocks, node)
		case mdDecision.MatchString(ln):
			var items []any
			for ; i < len(lines) && mdDecision.MatchString(lines[i]); i++ {
				items = append(items, map[string]any{"type": "decisionItem", "attrs": map[string]any{"localId": localID(), "state": "DECIDED"},
					"content": inlineContent(mdDecision.FindStringSubmatch(lines[i])[2])})
			}
			blocks = append(blocks, map[string]any{"type": "decisionList", "attrs": map[string]any{"localId": localID()}, "content": items})
		case mdTask.MatchString(ln):
			var node any
			node, i = parseMDTasks(lines, i, len(mdTask.FindStringSubmatch(ln)[1]))
			blocks = append(blocks, node)
		case strings.HasPrefix(ln, "```"):
			lang := strings.TrimSpace(strings.TrimPrefix(ln, "```"))
			var code []string
			i++
			for i < len(lines) && !strings.HasPrefix(lines[i], "```") {
				code = append(code, lines[i])
				i++
			}
			i++ // the closing fence
			node := map[string]any{"type": "codeBlock", "content": []any{}}
			if text := strings.Join(code, "\n"); text != "" {
				node["content"] = []any{map[string]any{"type": "text", "text": text}}
			}
			if lang != "" {
				node["attrs"] = map[string]any{"language": lang}
			}
			blocks = append(blocks, node)
		case mdHeading.MatchString(ln):
			m := mdHeading.FindStringSubmatch(ln)
			blocks = append(blocks, map[string]any{"type": "heading", "attrs": map[string]any{"level": len(m[1])},
				"content": parseInline(m[2], nil)})
			i++
		case strings.TrimSpace(ln) == "---":
			blocks = append(blocks, map[string]any{"type": "rule"})
			i++
		case strings.HasPrefix(ln, ">"):
			var inner []string
			for i < len(lines) && strings.HasPrefix(lines[i], ">") {
				inner = append(inner, strings.TrimPrefix(strings.TrimPrefix(lines[i], ">"), " "))
				i++
			}
			blocks = append(blocks, map[string]any{"type": "blockquote", "content": parseMDBlocks(inner, kept)})
		case mdBullet.MatchString(ln) || mdOrdered.MatchString(ln):
			m := mdBullet.FindStringSubmatch(ln)
			if m == nil {
				m = mdOrdered.FindStringSubmatch(ln)
			}
			var node any
			node, i = parseMDList(lines, i, len(m[1]))
			blocks = append(blocks, node)
		default:
			var para []string
			for i < len(lines) && strings.TrimSpace(lines[i]) != "" && !startsBlock(lines[i]) && !tableAt(lines, i) {
				para = append(para, lines[i])
				i++
			}
			blocks = append(blocks, paragraph(para))
		}
	}
	return blocks
}

// startsBlock reports whether ln opens a block other than a paragraph.
func startsBlock(ln string) bool {
	t := strings.TrimSpace(ln)
	return keepLine.MatchString(t) || tableShell.MatchString(t) || mdCard.MatchString(t) || mdMedia.MatchString(t) || opensContainer(t) || closesContainer(t) || strings.HasPrefix(ln, "```") || strings.HasPrefix(ln, ">") || mdHeading.MatchString(ln) ||
		t == "---" || mdBullet.MatchString(ln) || mdOrdered.MatchString(ln) || mdDecision.MatchString(ln)
}

// mdCard is a card line, <!-- card: https://… -->.
var mdCard = regexp.MustCompile(`^<!-- card: (\S+) -->$`)

// mdMedia is an image line pointed at a media file (MediaScheme).
var mdMedia = regexp.MustCompile(`^!\[([^\]]*)\]\(` + MediaScheme + `([0-9a-fA-F-]{36})\)$`)

// tableShell is the marker line above a table edited as markdown, kept
// for its layout (see keptTable).
var tableShell = regexp.MustCompile(`^<!-- table:(\d+)\b.*-->$`)

// tableAt reports whether a pipe table starts at lines[i]: a row, then a
// separator row.
func tableAt(lines []string, i int) bool {
	return i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") &&
		strings.Contains(lines[i+1], "-") && mdTableSep.MatchString(strings.TrimSpace(lines[i+1]))
}

// parseMDTable reads the pipe table at lines[i] and returns it and the
// next line. An empty header row stands for a table without one.
func parseMDTable(lines []string, i int) (map[string]any, int) {
	header := splitCells(lines[i])
	var body [][]string
	for i += 2; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
		body = append(body, splitCells(lines[i]))
	}
	cols := len(header)
	for _, r := range body {
		cols = max(cols, len(r))
	}
	row := func(cells []string, typ string) any {
		var out []any
		for c := range cols {
			text := ""
			if c < len(cells) {
				text = cells[c]
			}
			cell := map[string]any{"type": typ}
			for { // its markers: a background, a header cell
				if m := mdCellBG.FindStringSubmatch(text); m != nil {
					cell["attrs"] = map[string]any{"background": m[1]}
					text = text[len(m[0]):]
				} else if rest, ok := strings.CutPrefix(text, "<!-- th -->"); ok {
					cell["type"], text = "tableHeader", strings.TrimSpace(rest)
				} else {
					break
				}
			}
			cell["content"] = cellBlocks(text)
			out = append(out, cell)
		}
		return map[string]any{"type": "tableRow", "content": out}
	}
	var rows []any
	if slices.ContainsFunc(header, func(c string) bool { return c != "" }) || len(body) == 0 {
		rows = append(rows, row(header, "tableHeader"))
	}
	for _, r := range body {
		rows = append(rows, row(r, "tableCell"))
	}
	return map[string]any{"type": "table", "content": rows}, i
}

// cellBlocks is a cell's text as its paragraphs: <br> breaks a line, an
// empty line between two (<br><br>) starts the next paragraph.
func cellBlocks(text string) []any {
	var paras []any
	var lines []string
	for _, ln := range CellLines(text) {
		if ln == "" && len(lines) > 0 {
			paras, lines = append(paras, paragraph(lines)), nil
			continue
		}
		lines = append(lines, ln)
	}
	return append(paras, paragraph(lines))
}

// mdCellBG is a cell's background marker, <!-- bg:#deebff -->.
var mdCellBG = regexp.MustCompile(`^<!-- bg:(#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?) -->\s*`)

// splitCells is a table row's cells, trimmed, on its unescaped pipes; an
// escaped pipe is kept as a pipe.
func splitCells(ln string) []string {
	ln = strings.TrimPrefix(strings.TrimSpace(ln), "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(ln); i++ {
		switch {
		case ln[i] == '\\' && i+1 < len(ln) && ln[i+1] == '|':
			cur.WriteByte('|')
			i++
		case ln[i] == '|':
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(ln[i])
		}
	}
	if rest := strings.TrimSpace(cur.String()); rest != "" {
		cells = append(cells, rest)
	}
	return cells
}

// parseMDTasks reads a task list at indent from lines[i], a deeper one
// nested in it, and returns it and the next line.
func parseMDTasks(lines []string, i, indent int) (any, int) {
	var items []any
	for i < len(lines) {
		m := mdTask.FindStringSubmatch(lines[i])
		if m == nil || len(m[1]) < indent {
			break
		}
		if len(m[1]) > indent {
			var sub any
			sub, i = parseMDTasks(lines, i, len(m[1]))
			items = append(items, sub)
			continue
		}
		state := "TODO"
		if m[2] != " " {
			state = "DONE"
		}
		items = append(items, map[string]any{"type": "taskItem", "attrs": map[string]any{"localId": localID(), "state": state}, "content": inlineContent(m[3])})
		i++
	}
	return map[string]any{"type": "taskList", "attrs": map[string]any{"localId": localID()}, "content": items}, i
}

// localID is a fresh id for a task or decision, which Jira requires.
func localID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// inlineContent is s's inline nodes, never nil: Jira refuses a null.
func inlineContent(s string) []any {
	if out := parseInline(s, nil); out != nil {
		return out
	}
	return []any{}
}

// parseMDList reads a list at indent from lines[i], with the lists nested
// under its items, and returns it and the next line.
func parseMDList(lines []string, i, indent int) (any, int) {
	ordered := mdOrdered.MatchString(lines[i])
	re, typ := mdBullet, "bulletList"
	if ordered {
		re, typ = mdOrdered, "orderedList"
	}
	node := map[string]any{"type": typ}
	if n, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(lines[i], ".", 2)[0])); ordered && n != 1 {
		node["attrs"] = map[string]any{"order": n}
	}
	var items []any
	for i < len(lines) {
		m := re.FindStringSubmatch(lines[i])
		if m == nil || len(m[1]) != indent || mdTask.MatchString(lines[i]) {
			break
		}
		content := []any{paragraph([]string{m[2]})}
		i++
		for i < len(lines) {
			n := mdBullet.FindStringSubmatch(lines[i])
			if n == nil {
				n = mdOrdered.FindStringSubmatch(lines[i])
			}
			if n == nil || len(n[1]) <= indent {
				break
			}
			var sub any
			if mdTask.MatchString(lines[i]) {
				sub, i = parseMDTasks(lines, i, len(n[1]))
			} else {
				sub, i = parseMDList(lines, i, len(n[1]))
			}
			content = append(content, sub)
		}
		items = append(items, map[string]any{"type": "listItem", "content": content})
	}
	node["content"] = items
	return node, i
}

// paragraph is lines as one paragraph, joined by hard breaks.
func paragraph(lines []string) map[string]any {
	content := []any{}
	for i, ln := range lines {
		if i > 0 {
			content = append(content, map[string]any{"type": "hardBreak"})
		}
		content = append(content, parseInline(ln, nil)...)
	}
	return map[string]any{"type": "paragraph", "content": content}
}

// mdSpans are the inline markers, longest first so ** wins over *.
var mdSpans = []struct{ open, close, mark string }{
	{"**", "**", "strong"}, {"~~", "~~", "strike"}, {"*", "*", "em"}, {"`", "`", "code"},
}

// mdTagOpen is an opening tag for a mark markdown lacks: <u>, <sub>,
// <sup>, <span style="color:#rrggbb">, <span style="background-color:…">.
var mdTagOpen = regexp.MustCompile(`^<(?:(u|sub|sup)|(span) style="(color|background-color):\s*(#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?);?")>`)

// mdStatus is a status lozenge: <status color="green">DONE</status>.
var mdStatus = regexp.MustCompile(`^<status color="(neutral|purple|blue|red|yellow|green)">([^<\n]+)</status>`)

// mdDate is a date, <date>2026-09-30</date>; mdAutolink a smart link,
// <https://…>.
var (
	mdDate     = regexp.MustCompile(`^<date>(\d{4}-\d{2}-\d{2})</date>`)
	mdAutolink = regexp.MustCompile(`^<(https?://[^\s<>]+)>`)
)

// tagMark is the mark an mdTagOpen match stands for.
func tagMark(tag []string) map[string]any {
	switch {
	case tag[1] == "u":
		return map[string]any{"type": "underline"}
	case tag[1] != "":
		return map[string]any{"type": "subsup", "attrs": map[string]any{"type": tag[1]}}
	case tag[3] == "color":
		return map[string]any{"type": "textColor", "attrs": map[string]any{"color": tag[4]}}
	}
	return map[string]any{"type": "backgroundColor", "attrs": map[string]any{"color": tag[4]}}
}

// closingTag is the index in s of the </name> closing a tag just opened,
// nested ones of the same name skipped; -1 when none does.
func closingTag(s, name string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case strings.HasPrefix(s[i:], "</"+name+">"):
			if depth == 0 {
				return i
			}
			depth--
		case strings.HasPrefix(s[i:], "<"+name+">") || strings.HasPrefix(s[i:], "<"+name+" "):
			depth++
		}
	}
	return -1
}

// isASCIIPunct is whether c may be backslash-escaped, as in CommonMark.
func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}

// mdEmoji is a :shortcode: at a string's start.
var mdEmoji = regexp.MustCompile(`^:[a-zA-Z0-9_+\-]+:`)

// emojiAt is the shortcode of an emoji the table knows at s[i:], and its
// length: one standing alone, not in a time (10:30:00), a word or `quotes`.
func emojiAt(s string, i int) (short string, n int, ok bool) {
	if s[i] != ':' || i > 0 && isWordByte(s[i-1]) {
		return "", 0, false
	}
	short = mdEmoji.FindString(s[i:])
	if short == "" || i+len(short) < len(s) && isWordByte(s[i+len(short)]) || emoji.Glyph(short[1:len(short)-1]) == "" {
		return "", 0, false
	}
	return short, len(short), true
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '`'
}

// parseInline turns a line into text nodes carrying marks (plus those of
// the span it sits in).
func parseInline(s string, marks []any) []any {
	var out []any
	text := ""
	emit := func() {
		if text != "" {
			node := map[string]any{"type": "text", "text": text}
			if len(marks) > 0 {
				node["marks"] = slices.Clone(marks)
			}
			out = append(out, node)
			text = ""
		}
	}
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) { // an escape: the character itself
			text += s[i+1 : i+2]
			if s[i+1] == '@' {
				text += escapedAt
			}
			i += 2
			continue
		}
		if m := mdDate.FindStringSubmatch(s[i:]); m != nil {
			if day, err := time.Parse(time.DateOnly, m[1]); err == nil {
				emit()
				out = append(out, map[string]any{"type": "date", "attrs": map[string]any{"timestamp": strconv.FormatInt(day.UnixMilli(), 10)}})
				i += len(m[0])
				continue
			}
		}
		if m := mdAutolink.FindStringSubmatch(s[i:]); m != nil { // a smart link takes no marks
			emit()
			out = append(out, map[string]any{"type": "inlineCard", "attrs": map[string]any{"url": m[1]}})
			i += len(m[0])
			continue
		}
		if s[i] == '[' {
			if end := strings.Index(s[i:], "]("); end > 0 {
				if close := strings.IndexByte(s[i+end:], ')'); close > 0 {
					label, href := s[i+1:i+end], s[i+end+2:i+end+close]
					emit()
					attrs := map[string]any{"href": href}
					if h, title, ok := strings.Cut(href, ` "`); ok && strings.HasSuffix(title, `"`) && !strings.Contains(h, " ") {
						attrs["href"] = h // [text](url "title")
						if title = strings.TrimSuffix(title, `"`); title != "" {
							attrs["title"] = title
						}
					}
					link := map[string]any{"type": "link", "attrs": attrs}
					out = append(out, parseInline(label, append(slices.Clone(marks), link))...)
					i += end + close + 1
					continue
				}
			}
		}
		if m := mdStatus.FindStringSubmatch(s[i:]); m != nil { // a status takes no marks
			emit()
			out = append(out, map[string]any{"type": "status", "attrs": map[string]any{"text": m[2], "color": m[1], "style": "mixedCase", "localId": localID()}})
			i += len(m[0])
			continue
		}
		if tag := mdTagOpen.FindStringSubmatch(s[i:]); tag != nil {
			name := tag[1] + tag[2]
			if end := closingTag(s[i+len(tag[0]):], name); end >= 0 {
				emit()
				inner := s[i+len(tag[0]) : i+len(tag[0])+end]
				out = append(out, parseInline(inner, append(slices.Clone(marks), tagMark(tag)))...)
				i += len(tag[0]) + end + len("</"+name+">")
				continue
			}
		}
		if short, n, ok := emojiAt(s, i); ok { // an emoji takes no marks
			emit()
			out = append(out, map[string]any{"type": "emoji", "attrs": map[string]any{"shortName": short, "text": emoji.Glyph(short[1 : len(short)-1])}})
			i += n
			continue
		}
		if strings.HasPrefix(s[i:], "***") { // bold and italic at once
			if end := strings.Index(s[i+3:], "***"); end > 0 {
				emit()
				both := append(slices.Clone(marks), map[string]any{"type": "strong"}, map[string]any{"type": "em"})
				out = append(out, parseInline(s[i+3:i+3+end], both)...)
				i += 3 + end + 3
				continue
			}
		}
		matched := false
		for _, sp := range mdSpans {
			if !strings.HasPrefix(s[i:], sp.open) {
				continue
			}
			rest := s[i+len(sp.open):]
			end := strings.Index(rest, sp.close)
			if end <= 0 {
				continue
			}
			emit()
			inner := rest[:end]
			mk := map[string]any{"type": sp.mark}
			if sp.mark == "code" {
				out = append(out, map[string]any{"type": "text", "text": inner, "marks": append(slices.Clone(marks), mk)})
			} else {
				out = append(out, parseInline(inner, append(slices.Clone(marks), mk))...)
			}
			i += len(sp.open) + end + len(sp.close)
			matched = true
			break
		}
		if !matched {
			text += s[i : i+1]
			i++
		}
	}
	emit()
	return out
}

// Panels and expands edit as their blocks between two marker lines:
// <!-- panel:success --> … <!-- /panel -->, <!-- expand: Title --> …
// <!-- /expand -->.
var (
	panelOpen   = regexp.MustCompile(`^<!-- panel:([a-z]+) -->$`)
	panelClose  = "<!-- /panel -->"
	expandOpen  = regexp.MustCompile(`^<!-- expand(?:: (.*))? -->$`)
	expandClose = "<!-- /expand -->"
	blockOpen   = regexp.MustCompile(`^<!-- block:(\d+)\b.*-->$`)
	blockClose  = "<!-- /block -->"
)

// opensContainer and closesContainer report whether a trimmed line is a
// container's opening or closing marker.
func opensContainer(ln string) bool {
	return panelOpen.MatchString(ln) || expandOpen.MatchString(ln) || blockOpen.MatchString(ln)
}

func closesContainer(ln string) bool {
	return ln == panelClose || ln == expandClose || ln == blockClose
}

// containerEnd is the index of the marker closing the container opened at
// lines[i], nested containers and code fences skipped; len(lines) when
// none does.
func containerEnd(lines []string, i int) int {
	depth := 0
	fence := false
	for j := i; j < len(lines); j++ {
		ln := strings.TrimSpace(lines[j])
		switch {
		case strings.HasPrefix(lines[j], "```"):
			fence = !fence
		case fence:
		case opensContainer(ln):
			depth++
		case closesContainer(ln):
			if depth--; depth == 0 {
				return j
			}
		}
	}
	return len(lines)
}
