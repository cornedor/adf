package adf

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// ToPlainMarkdown is ToMarkdown for a renderer that doesn't know the dialect:
// it adds no tags and no <!-- markers -->. A status or date is its text, a card its
// URL, a decision a list item; an expand's title stands above it in bold, a
// picture is named, each table cell is one line. Colours, underlines, and
// panel and column edges are left out. It is to read, not to parse back.
//
// What people wrote stays as they wrote it: a "<img>" typed in Jira or a link
// to javascript: is still there, for the renderer to escape or refuse.
func ToPlainMarkdown(raw json.RawMessage) string {
	var doc Node
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	var b strings.Builder
	writeBlocks(&b, plainNodes(doc.Content), "")
	return strings.TrimSpace(b.String())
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
		return []Node{n}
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
		return []Node{textNode("[file]", "em")}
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
			return append([]Node{plainPara(textNode(title, "strong"))}, plainNodes(n.Content)...)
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
					add(textNode(l, "code"))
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
		if n.Type == "hardBreak" {
			out[i] = textNode(" ")
		}
		out[i].Text = strings.ReplaceAll(out[i].Text, "\n", " ")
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
