// Package adf reads and writes the Atlassian Document Format (ADF), the JSON
// Jira and Confluence Cloud keep rich text in.
//
// ToMarkdown turns a document into markdown to show, FromMarkdown turns
// markdown into a document. Editing an existing document goes through
// ToEditable and FromMarkdownKept instead: what markdown can't carry (a
// macro, a merged table) stands in the text as a placeholder and comes back
// untouched.
//
// Markdown has no panels, expands, colours or status lozenges, so the
// dialect writes those as HTML comments and tags; README.md lists them.
// The web package draws the same dialect, and ADF itself, in a browser.
//
// The text is as its author wrote it: strip control characters before
// printing it to a terminal.
package adf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Node is one node in an Atlassian Document Format tree. Block and inline
// nodes share the shape; Text is set on leaf "text" nodes, Content holds
// children, Marks decorate text, Attrs carries node-specific fields (heading
// level, link href, code language, …). Unmarshal a document into one to walk
// it, or build one and marshal it for the functions here.
type Node struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Content []Node         `json:"content,omitempty"`
	Marks   []Mark         `json:"marks,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

// Mark is formatting on a text node.
type Mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// InlineNode is an inline node of typ with attrs, as JSON to keep.
func InlineNode(typ string, attrs map[string]any) json.RawMessage {
	out, _ := json.Marshal(map[string]any{"type": typ, "attrs": attrs})
	return out
}

// Check is raw if it is an ADF document, nil when it has no content.
func Check(raw json.RawMessage) (json.RawMessage, error) {
	var d struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &d) != nil || d.Type != "doc" {
		return nil, fmt.Errorf("adf: not a document")
	}
	if len(d.Content) == 0 {
		return nil, nil
	}
	return raw, nil
}

// Fingerprint names a document's content, whatever its key order: compare it
// before a save to tell whether someone changed the document since. No
// document and null have the same one.
func Fingerprint(raw json.RawMessage) string {
	var v any
	if len(raw) > 0 && json.Unmarshal(raw, &v) != nil {
		v = string(raw)
	}
	b, _ := json.Marshal(v) // keys sorted: the same document, the same mark
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:12])
}

// ToggleTask is raw with its nth task item set done or not, the rest of the
// document as it is. n counts from 1 in reading order, items in tables not
// counted, as web/js/md.js numbers them. It fails when the document no longer
// has total items or the nth is already in that state.
func ToggleTask(raw json.RawMessage, n, total int, done bool) (any, error) {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("unreadable document")
	}
	var items []map[string]any
	var walk func(any)
	walk = func(v any) {
		node, ok := v.(map[string]any)
		if !ok || node["type"] == "table" {
			return
		}
		if node["type"] == "taskItem" || node["type"] == "blockTaskItem" {
			items = append(items, node)
		}
		content, _ := node["content"].([]any)
		for _, c := range content {
			walk(c)
		}
	}
	walk(doc)
	changed := fmt.Errorf("the document changed since it was shown; refresh")
	if len(items) != total || n < 1 || n > total {
		return nil, changed
	}
	attrs, _ := items[n-1]["attrs"].(map[string]any)
	if attrs == nil || (attrs["state"] == "DONE") == done {
		return nil, changed
	}
	attrs["state"] = map[bool]string{true: "DONE", false: "TODO"}[done]
	return doc, nil
}
