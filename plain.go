package adf

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cornedor/emoji"
)

// ToPlainMarkdown is ToMarkdown for a renderer that doesn't know the dialect:
// it adds no tags and no <!-- markers -->. A status or date is its text, a card its
// URL, an emoji its glyph, a decision a list item; an expand's title stands above it in bold, a
// picture is named, each table cell is one line. Colours, underlines, and
// panel and column edges are left out. It is to read, not to parse back.
//
// What people wrote stays as they wrote it: a "<img>" typed in Jira or a link
// to javascript: is still there, for the renderer to escape or refuse, and a
// line that starts with "# " is a heading.
func ToPlainMarkdown(raw json.RawMessage) string {
	var doc Node
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return strings.TrimSpace(writePlain(plainNodes(doc.Content), "\n\n"))
}

// writePlain is blocks, sep between them, with everything in a list item
// indented as far as its marker, as CommonMark wants it.
func writePlain(nodes []Node, sep string) string {
	var b strings.Builder
	for _, n := range nodes {
		var s string
		switch n.Type {
		case "bulletList", "orderedList", "taskList":
			s = plainList(n)
		case "heading":
			level := 2
			if v, ok := n.Attrs["level"].(float64); ok && v >= 1 && v <= 6 {
				level = int(v)
			}
			s = strings.Repeat("#", level) + " " + inline(oneLine(n.Content))
		case "codeBlock":
			fence := "```"
			for strings.Contains(codeText(n.Content), fence) {
				fence += "`"
			}
			lang, _ := n.Attrs["language"].(string)
			s = fence + lang + "\n" + codeText(n.Content) + "\n" + fence
		case "blockquote":
			s = "> " + strings.ReplaceAll(writePlain(n.Content, "\n\n"), "\n", "\n> ")
		case "paragraph", "rule", "table", "extension":
			var w strings.Builder
			writeBlock(&w, n, "")
			s = strings.Trim(w.String(), "\n")
		default:
			s = writePlain(n.Content, sep)
			if s == "" {
				s = inline([]Node{n})
			}
		}
		if s == "" {
			continue
		}
		if b.Len() > 0 {
			if sep == "\n" && (!isList(n) || n.Type == "orderedList" && listOrder(n) != 1 || bareMarker(s)) {
				b.WriteString("\n") // a blank line, or it would run on in the paragraph before
			}
			b.WriteString(sep)
		}
		b.WriteString(s)
	}
	return b.String()
}

// bareMarker: a list whose first item is empty. Under a line of text, "-" would
// make that a heading and "1." would be text.
func bareMarker(list string) bool {
	first, _, _ := strings.Cut(list, "\n")
	return !strings.Contains(first, " ")
}

func isList(n Node) bool {
	return n.Type == "bulletList" || n.Type == "orderedList" || n.Type == "taskList"
}

// indentRest is s with every line but the first n further in, empty ones left
// empty.
func indentRest(s string, n int) string {
	lines := strings.Split(s, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = strings.Repeat(" ", n) + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

func plainList(n Node) string {
	var items []string
	num, marker := listOrder(n), "- "
	for _, it := range n.Content {
		box := ""
		switch it.Type {
		case "taskList": // the tasks under the one before
			items = append(items, "  "+indentRest(plainList(it), 2))
			continue
		case "taskItem", "blockTaskItem":
			box = "[ ] "
			if it.Attrs["state"] == "DONE" {
				box = "[x] "
			}
		}
		if n.Type == "orderedList" {
			marker = strconv.Itoa(num) + ". "
			num++
		}
		var text string
		if it.Type == "taskItem" {
			text = inline(it.Content)
		} else {
			text = writePlain(it.Content, "\n")
		}
		items = append(items, strings.TrimRight(marker+box+indentRest(text, len(marker)), " "))
	}
	return strings.Join(items, "\n")
}

func plainNodes(nodes []Node) []Node {
	var out []Node
	for _, n := range nodes {
		out = append(out, plainNode(n)...)
	}
	return out
}

// plainNode is n in nodes markdown has words for.
func plainNode(n Node) []Node {
	switch n.Type {
	case "text":
		n.Marks = slices.DeleteFunc(slices.Clone(n.Marks), func(m Mark) bool {
			return slices.Contains([]string{"underline", "subsup", "textColor", "backgroundColor"}, m.Type)
		})
		return plainText(n)
	case "hardBreak":
		return []Node{textNode("  \n")} // two spaces, or a renderer joins the lines
	case "emoji":
		short, _ := n.Attrs["shortName"].(string)
		text, _ := n.Attrs["text"].(string)
		return []Node{textNode(cmp.Or(emoji.Glyph(strings.Trim(short, ":")), text, short))}
	case "status":
		s, _ := n.Attrs["text"].(string)
		if n.Attrs["style"] != "mixedCase" {
			s = strings.ToUpper(s)
		}
		return []Node{textNode(s)}
	case "date":
		ms, ok := millis(n.Attrs["timestamp"])
		if !ok {
			return nil
		}
		return []Node{textNode(time.UnixMilli(ms).UTC().Format("2006-01-02"))}
	case "mediaInline":
		return []Node{textNode("[file]")}
	case "inlineCard":
		href, _ := n.Attrs["url"].(string)
		return []Node{textNode(mdHref(href))}
	case "blockCard", "embedCard":
		href, _ := n.Attrs["url"].(string)
		return []Node{plainPara(textNode(mdHref(href)))}
	case "panel", "layoutSection", "layoutColumn":
		return plainNodes(n.Content)
	case "expand", "nestedExpand":
		if title, _ := n.Attrs["title"].(string); title != "" {
			return append([]Node{plainPara(plainText(textNode(title, "strong"))...)}, plainNodes(n.Content)...)
		}
		return plainNodes(n.Content)
	case "decisionList":
		var items []Node
		for _, it := range n.Content {
			items = append(items, Node{Type: "listItem", Content: []Node{plainPara(plainNodes(it.Content)...)}})
		}
		return []Node{{Type: "bulletList", Content: items}}
	case "bulletList":
		n.Attrs = nil // laneway's tree marker
	case "mediaGroup", "mediaSingle":
		return plainMedia(n)
	case "table":
		hasHeader := headerRow(n)
		rows := plainNodes(n.Content)
		for i, row := range rows {
			for j := range row.Content {
				if i > 0 || !hasHeader { // markdown has no other header cells
					row.Content[j].Type = "tableCell"
				}
			}
		}
		n.Content = rows
		return []Node{n}
	case "tableCell", "tableHeader":
		n.Attrs = nil // its background
		n.Content = []Node{plainCell(plainNodes(n.Content))}
		return []Node{n}
	}
	n.Content = plainNodes(n.Content)
	return []Node{n}
}

// plainMedia is a paragraph per file, its name or "attachment", and the
// caption's.
func plainMedia(n Node) []Node {
	var out []Node
	for _, c := range n.Content {
		switch c.Type {
		case "media":
			name, _ := c.Attrs["alt"].(string)
			if name = strings.TrimSpace(name); name == "" {
				name = "attachment"
			}
			out = append(out, plainPara(textNode("["+name+"]", "em")))
		case "caption":
			out = append(out, plainPara(plainNodes(c.Content)...))
		}
	}
	return out
}

// plainCell is a cell's blocks on one line: a space where a line or a block ends.
func plainCell(blocks []Node) Node {
	var line []Node
	add := func(nodes ...Node) {
		if len(line) > 0 {
			line = append(line, textNode(" "))
		}
		line = append(line, nodes...)
	}
	for _, n := range blocks {
		switch n.Type {
		case "paragraph", "heading":
			add(oneLine(n.Content)...)
		case "codeBlock":
			for l := range strings.SplitSeq(codeText(n.Content), "\n") {
				if strings.TrimSpace(l) != "" {
					add(textNode(codeSpan(l)))
				}
			}
		default:
			add(textNode(flatText([]Node{n})))
		}
	}
	return plainPara(line...)
}

// oneLine is inline nodes with their line breaks as spaces.
func oneLine(nodes []Node) []Node {
	out := slices.Clone(nodes)
	for i, n := range out {
		if n.Text == "  \n" {
			out[i].Text = " "
		}
		out[i].Text = strings.ReplaceAll(out[i].Text, "\n", " ")
	}
	return out
}

// plainText is a text node with the spaces at its ends outside its marks:
// "** a**" is no bold.
func plainText(n Node) []Node {
	core := strings.TrimSpace(n.Text)
	if core == "" || len(n.Marks) == 0 {
		return []Node{n}
	}
	lead, trail, _ := strings.Cut(n.Text, core)
	n.Text = core
	if i := slices.IndexFunc(n.Marks, func(m Mark) bool { return m.Type == "code" }); i >= 0 && strings.Contains(core, "`") {
		n.Text, n.Marks = codeSpan(core), slices.Delete(slices.Clone(n.Marks), i, i+1)
	}
	out := []Node{n}
	if lead != "" {
		out = slices.Insert(out, 0, textNode(lead))
	}
	if trail != "" {
		out = append(out, textNode(trail))
	}
	return out
}

func plainPara(content ...Node) Node { return Node{Type: "paragraph", Content: content} }

func textNode(s string, marks ...string) Node {
	n := Node{Type: "text", Text: s}
	for _, m := range marks {
		n.Marks = append(n.Marks, Mark{Type: m})
	}
	return n
}
