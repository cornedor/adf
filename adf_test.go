package adf

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestToMarkdown(t *testing.T) {
	tests := []struct {
		name string
		adf  string
		want string
	}{
		{
			name: "nil description",
			adf:  `null`,
			want: "",
		},
		{
			name: "paragraph with marks",
			adf: `{"type":"doc","content":[
				{"type":"paragraph","content":[
					{"type":"text","text":"Hello "},
					{"type":"text","text":"bold","marks":[{"type":"strong"}]},
					{"type":"text","text":" and "},
					{"type":"text","text":"code","marks":[{"type":"code"}]}
				]}
			]}`,
			want: "Hello **bold** and `code`",
		},
		{
			name: "link mark",
			adf: `{"type":"doc","content":[
				{"type":"paragraph","content":[
					{"type":"text","text":"site","marks":[{"type":"link","attrs":{"href":"https://x.test"}}]}
				]}
			]}`,
			want: "[site](https://x.test)",
		},
		{
			name: "link href with parens and a space",
			adf: `{"type":"doc","content":[
				{"type":"paragraph","content":[
					{"type":"text","text":"Go","marks":[{"type":"link","attrs":{"href":"https://en.wikipedia.org/wiki/Go_(lang) x"}}]}
				]}
			]}`,
			want: "[Go](https://en.wikipedia.org/wiki/Go_%28lang%29%20x)",
		},
		{
			name: "heading and bullet list",
			adf: `{"type":"doc","content":[
				{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Title"}]},
				{"type":"bulletList","content":[
					{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]},
					{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"}]}]}
				]}
			]}`,
			want: "## Title\n\n- one\n- two",
		},
		{
			name: "code block keeps verbatim",
			adf: `{"type":"doc","content":[
				{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"a := 1"}]}
			]}`,
			want: "```go\na := 1\n```",
		},
		{
			name: "inline date and status keep their attrs",
			adf: `{"type":"doc","content":[
				{"type":"paragraph","content":[{"type":"text","text":"Due "},
					{"type":"date","attrs":{"timestamp":"1790380800000"}},
					{"type":"text","text":" is "},
					{"type":"status","attrs":{"text":"Blocked","color":"red"}}]}
			]}`,
			want: `Due <date>2026-09-26</date> is <status color="red">BLOCKED</status>`,
		},
		{
			name: "date with a numeric timestamp",
			adf:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"date","attrs":{"timestamp":1790380800000}}]}]}`,
			want: "<date>2026-09-26</date>",
		},
		{
			name: "unknown block degrades to text",
			adf: `{"type":"doc","content":[
				{"type":"panel","content":[{"type":"paragraph","content":[{"type":"text","text":"note"}]}]}
			]}`,
			want: "note",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ToMarkdown(json.RawMessage(tt.adf))
			if got != tt.want {
				t.Errorf("ToMarkdown()\n got: %q\nwant: %q", got, tt.want)
			}
		})
	}
}

// TestPageTreeMarkdown: laneway-server's page tree reads as its list
// between tree markers.
func TestPageTreeMarkdown(t *testing.T) {
	item := func(text string, kids ...any) any {
		c := []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text,
			"marks": []any{map[string]any{"type": "link", "attrs": map[string]any{"href": "https://x.test/wiki/" + text}}}}}}}
		if len(kids) > 0 {
			c = append(c, map[string]any{"type": "bulletList", "content": kids})
		}
		return map[string]any{"type": "listItem", "content": c}
	}
	doc, _ := json.Marshal(map[string]any{"type": "doc", "version": 1, "content": []any{map[string]any{"type": "bulletList",
		"attrs":   map[string]any{"lanewayTree": map[string]any{"open": 2, "toggleAll": true, "search": false}},
		"content": []any{item("Deploys", item("Rollback")), item("Oncall")}}}})
	want := "<!-- tree: open=2, toggle -->\n\n- [Deploys](https://x.test/wiki/Deploys)\n  - [Rollback](https://x.test/wiki/Rollback)\n- [Oncall](https://x.test/wiki/Oncall)\n\n<!-- /tree -->"
	if got := strings.TrimSpace(ToMarkdown(doc)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The addresses in a text, in <>; web/jstest/links.test.mjs has the same.
func TestFromTextLinks(t *testing.T) {
	for in, want := range linkCases(t) {
		var got strings.Builder
		var walk func(any)
		walk = func(v any) {
			n := v.(map[string]any)
			text, _ := n["text"].(string)
			if marks, ok := n["marks"].([]any); ok {
				href := marks[0].(map[string]any)["attrs"].(map[string]any)["href"]
				if href != text {
					t.Errorf("%q links to %q", text, href)
				}
				text = "<" + text + ">"
			}
			got.WriteString(text)
			content, _ := n["content"].([]any)
			for _, c := range content {
				walk(c)
			}
		}
		walk(FromText(in, nil))
		if got.String() != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got.String(), want)
		}
	}
	long := "http://a" + strings.Repeat(")", 200000)
	if got := trimURL(long); got != "http://a" {
		t.Errorf("long: %d bytes left", len(got))
	}
}

func linkCases(t *testing.T) map[string]string {
	b, err := os.ReadFile("web/jstest/links.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]string
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestFromText(t *testing.T) {
	t.Run("paragraphs and hardBreaks", func(t *testing.T) {
		doc := FromText("line one\nline two\n\nsecond para", nil)
		raw, _ := json.Marshal(doc)
		s := string(raw)
		if !strings.Contains(s, `"type":"doc"`) || !strings.Contains(s, `"version":1`) {
			t.Errorf("doc shape = %s", s)
		}
		if !strings.Contains(s, `"hardBreak"`) {
			t.Errorf("expected a hardBreak between lines: %s", s)
		}
		if !strings.Contains(s, `"line one"`) || !strings.Contains(s, `"second para"`) {
			t.Errorf("missing text: %s", s)
		}
	})

	t.Run("blockquote", func(t *testing.T) {
		doc := FromText("> quoted line\n\nmy reply", nil)
		raw, _ := json.Marshal(doc)
		s := string(raw)
		if !strings.Contains(s, `"type":"blockquote"`) {
			t.Errorf("expected a blockquote: %s", s)
		}
		if !strings.Contains(s, `"quoted line"`) || !strings.Contains(s, `"my reply"`) {
			t.Errorf("missing text: %s", s)
		}
	})

	t.Run("mention prepended to first paragraph", func(t *testing.T) {
		doc := FromText("> quoted\n\nthanks", &Mention{AccountID: "a1", DisplayName: "Ada"})
		raw, _ := json.Marshal(doc)
		s := string(raw)
		if !strings.Contains(s, `"type":"mention"`) || !strings.Contains(s, `"id":"a1"`) || !strings.Contains(s, `"@Ada"`) {
			t.Errorf("expected a mention node: %s", s)
		}
		// The mention must lead the reply paragraph, not sit inside the quote.
		if i, j := strings.Index(s, `"blockquote"`), strings.Index(s, `"mention"`); i < 0 || j < 0 || j < i {
			t.Errorf("mention should follow the blockquote: %s", s)
		}
	})
}

func TestMediaTitle(t *testing.T) {
	for _, c := range []struct {
		attrs map[string]any
		want  string
	}{
		{map[string]any{"layout": "center"}, ""},
		{map[string]any{"layout": "wrap-left", "width": 320.0, "widthType": "pixel"}, ` "320px wrap-left"`},
		{map[string]any{"layout": "center", "width": 66.5}, ` "66.5%"`},
		{map[string]any{"layout": "bad layout"}, ""},
	} {
		if got := mediaTitle(c.attrs); got != c.want {
			t.Errorf("mediaTitle(%v) = %q, want %q", c.attrs, got, c.want)
		}
	}
}

// editableDocs round trip: markdown out, the same document back.
var editableDocs = []string{
	`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Go","marks":[{"type":"link","attrs":{"href":"https://en.wikipedia.org/wiki/Go_(lang)"}}]}]}]}`,
	`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello "},{"type":"text","text":"bold","marks":[{"type":"strong"}]},{"type":"text","text":" and "},{"type":"text","text":"it","marks":[{"type":"em"}]}]}]}`,
	`{"type":"doc","content":[{"type":"heading","attrs":{"level":3},"content":[{"type":"text","text":"Steps"}]},
	  {"type":"orderedList","attrs":{"order":1},"content":[
	    {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]},
	      {"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"nested "},{"type":"text","text":"code","marks":[{"type":"code"}]}]}]}]}]},
	    {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"}]}]}]}]}`,
	`{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1\ny := 2"}]},
	  {"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"quoted"}]}]},{"type":"rule"},
	  {"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"text","text":"docs","marks":[{"type":"link","attrs":{"href":"https://x.test/a"}}]},{"type":"text","text":" or "},{"type":"text","text":"old","marks":[{"type":"strike"}]}]},
	  {"type":"paragraph","content":[{"type":"text","text":"line one"},{"type":"hardBreak"},{"type":"text","text":"line two with snake_case"}]}]}`,
}

func TestToEditable(t *testing.T) {
	for i, doc := range editableDocs {
		ed, err := ToEditable(json.RawMessage(doc))
		if err != nil || len(ed.Kept) != 0 {
			t.Errorf("doc %d: %v, kept %d", i, err, len(ed.Kept))
			continue
		}
		md := ed.Markdown
		back, _ := json.Marshal(FromMarkdown(md))
		if got := ToMarkdown(back); got != md {
			t.Errorf("doc %d markdown changed:\n%s\n---\n%s", i, md, got)
		}
	}
	if ed, err := ToEditable(nil); err != nil || ed.Markdown != "" {
		t.Errorf("empty = %q, %v", ed.Markdown, err)
	}
}

// TestToEditableKeeps: blocks markdown can't keep become
// placeholder lines, and saving puts them back untouched, wherever the
// line was moved; a deleted line drops its block. A mention stays inline
// as ⟦N @name⟧, its paragraph editable around it; stars that are text are
// escaped.
func TestToEditableKeeps(t *testing.T) {
	table := `{"type":"table","attrs":{"layout":"default"},"content":[{"type":"tableRow","content":[]}]}`
	mention := `{"type":"paragraph","content":[{"type":"text","text":"ping "},{"type":"mention","attrs":{"id":"x","text":"@Ann"}}]}`
	stars := `{"type":"paragraph","content":[{"type":"text","text":"5 * 3 * 2"}]}`
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"intro"}]},` + table + `,` + mention + `,` + stars + `]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := "intro\n\n<!-- keep:1 table: move or delete this line -->\n\n" +
		"ping @Ann\n\n" +
		`5 \* 3 \* 2`
	if ed.Markdown != want || len(ed.Kept) != 2 {
		t.Fatalf("markdown:\n%s\nkept %d", ed.Markdown, len(ed.Kept))
	}
	edited := "hey ⟦2 renamed⟧, ⟦1 not inline⟧ **ok**\n\nnew intro\n\n<!-- keep:1 table -->"
	out, _ := json.Marshal(FromMarkdownKept(edited, ed.Kept))
	var got struct {
		Content []json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(out, &got)
	para := `{"content":[{"text":"hey ","type":"text"},{"attrs":{"id":"x","text":"@Ann"},"type":"mention"},` +
		`{"text":", ⟦1 not inline⟧ ","type":"text"},{"marks":[{"type":"strong"}],"text":"ok","type":"text"}],"type":"paragraph"}`
	if len(got.Content) != 3 || string(got.Content[0]) != para || string(got.Content[2]) != table {
		t.Errorf("saved = %s", out)
	}
}

// TestEditableEscapes: text that reads as markdown ("**not bold**", "# 1",
// a backslash) edits escaped and saves as it was, not as a placeholder
// that would bring the old text back.
func TestEditableEscapes(t *testing.T) {
	for _, text := range []string{"before edit **bold**", "# not a heading", "- not a list", "1. no", "a \\ b `c` [d] ~~e~~", "<!-- keep:1 x -->"} {
		raw, _ := json.Marshal(map[string]any{"type": "doc", "version": 1, "content": []any{
			map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}})
		ed, err := ToEditable(raw)
		if err != nil || len(ed.Kept) != 0 {
			t.Errorf("%q: %q, kept %d, %v", text, ed.Markdown, len(ed.Kept), err)
			continue
		}
		back, _ := json.Marshal(FromMarkdownKept(ed.Markdown, ed.Kept))
		if got := ToMarkdown(back); got != text {
			t.Errorf("%q came back %q (edited as %q)", text, got, ed.Markdown)
		}
	}
	// Bold stays bold, around escaped text.
	doc, _ := json.Marshal(FromMarkdown(`**5 \* 3** \[x]`))
	if got := string(doc); !strings.Contains(got, `"text":"5 * 3"`) || !strings.Contains(got, `"text":" [x]"`) {
		t.Errorf("escapes = %s", got)
	}
}

// TestFromMarkdown: markdown written by hand, * bullets and all.
func TestFromMarkdown(t *testing.T) {
	doc, _ := json.Marshal(FromMarkdown("# Title\n\n* a\n* b\n  1. c\n\nplain **bold [link](https://x.test)**"))
	got := ToMarkdown(doc)
	want := "# Title\n\n- a\n- b\n  1. c\n\nplain **bold **[**link**](https://x.test)"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestLinkMentions(t *testing.T) {
	doc := FromText("thanks @Ada Lovelace and @Bob, see @Ada", nil)
	LinkMentions(doc, []Mention{{AccountID: "a1", DisplayName: "Ada Lovelace"}, {AccountID: "b1", DisplayName: "Bob"}})
	b, _ := json.Marshal(doc)
	got := string(b)
	for _, want := range []string{`"id":"a1","text":"@Ada Lovelace"`, `"id":"b1","text":"@Bob"`, `"text":", see @Ada"`} {
		if !strings.Contains(got, want) {
			t.Errorf("doc lacks %s: %s", want, got)
		}
	}
}

// The mentions in a text, in <>.
func TestLinkMentionsWholeNames(t *testing.T) {
	ms := []Mention{{"1", "Ada"}, {"2", "Ada Lovelace"}, {"3", "Jan"}, {"4", "Zoë"}, {"5", ""}}
	for in, want := range map[string]string{
		"@Adam and @Ada":            "@Adam and <@Ada>",
		"@Ada Lovelace, @Ada Lover": "<@Ada Lovelace>, <@Ada> Lover",
		"@Jan-Willem @Jan- @Jan's":  "@Jan-Willem <@Jan>- <@Jan>'s",
		"mail x@Ada.test (@Zoë)":    "mail x@Ada.test (<@Zoë>)",
		"@Ada@Jan @ @Zoe\u0308":     "<@Ada><@Jan> @ @Zoe\u0308",
	} {
		got := ""
		for _, n := range splitMentions(in, slices.SortedFunc(slices.Values(ms), func(a, b Mention) int { return len(b.DisplayName) - len(a.DisplayName) })) {
			if m := n.(map[string]any); m["type"] == "mention" {
				got += "<" + m["attrs"].(map[string]any)["text"].(string) + ">"
			} else {
				got += m["text"].(string)
			}
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestInlineLabel(t *testing.T) {
	for _, c := range []struct {
		n    Node
		want string
	}{
		{Node{Type: "date", Attrs: map[string]any{"timestamp": "1767225600000"}}, "2026-01-01"},
		{Node{Type: "emoji", Attrs: map[string]any{"shortName": ":smile:"}}, ":smile:"},
		{Node{Type: "inlineCard", Attrs: map[string]any{"url": "https://x.test/a_(b)"}}, "https://x.test/a_b"},
		{Node{Type: "status"}, "status"},
	} {
		if got := inlineLabel(c.n); got != c.want {
			t.Errorf("%s: %q, want %q", c.n.Type, got, c.want)
		}
	}
}

// TestEditablePanel: a panel edits as its blocks between marker lines, and
// saves back as a panel of its type, a mention in it kept inline.
func TestEditablePanel(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"panel","attrs":{"panelType":"success","localId":"p1"},"content":[
	  {"type":"paragraph","content":[{"type":"text","text":"Done when:","marks":[{"type":"strong"}]}]},
	  {"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"it works for "},{"type":"mention","attrs":{"id":"x","text":"@Ann"}}]}]}]}]},
	  {"type":"paragraph","content":[{"type":"text","text":"after"}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := "<!-- panel:success -->\n\n**Done when:**\n\n- it works for @Ann\n\n<!-- /panel -->\n\nafter"
	if ed.Markdown != want {
		t.Fatalf("markdown:\n%s\nwant\n%s", ed.Markdown, want)
	}
	edited := strings.Replace(ed.Markdown, "Done when:", "Ready when:", 1)
	out, _ := json.Marshal(FromMarkdownKept(edited, ed.Kept))
	for _, s := range []string{`"type":"panel"`, `"panelType":"success"`, `"text":"Ready when:"`, `"type":"mention"`} {
		if !strings.Contains(string(out), s) {
			t.Errorf("saved lacks %s: %s", s, out)
		}
	}
	var got struct {
		Content []struct{ Type string } `json:"content"`
	}
	_ = json.Unmarshal(out, &got)
	if len(got.Content) != 2 || got.Content[0].Type != "panel" || got.Content[1].Type != "paragraph" {
		t.Errorf("saved blocks = %+v", got.Content)
	}
}

// TestEditableTrailingSpace: a space ending a paragraph, gone in markdown
// and unseen in Jira, doesn't make the description uneditable.
func TestEditableTrailingSpace(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"due on "},
	  {"type":"date","attrs":{"timestamp":"1788220800000"}},{"type":"text","text":" or later. "}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil || len(ed.Kept) != 0 || ed.Markdown != "due on <date>2026-09-01</date> or later." {
		t.Fatalf("%q, kept %d, %v", ed.Markdown, len(ed.Kept), err)
	}
}

// TestEmoji: a known :shortcode: saves as Jira's emoji node, not as text;
// an emoji node edits as its shortcode and saves back as one; text that
// only looks like one (a time, an unknown name) stays text.
func TestEmoji(t *testing.T) {
	doc, _ := json.Marshal(FromMarkdown("ship it :rocket: at 10:30 :nosuchemoji: **:tada:**"))
	got := string(doc)
	for _, want := range []string{`{"attrs":{"shortName":":rocket:","text":"🚀"},"type":"emoji"}`, `"shortName":":tada:"`, `at 10:30 :nosuchemoji: `} {
		if !strings.Contains(got, want) {
			t.Errorf("saved lacks %s:\n%s", want, got)
		}
	}
	para := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"nice "},{"type":"emoji","attrs":{"shortName":":thumbsup:","id":"1f44d","text":"👍"}},{"type":"text","text":" but :smile: is typed"}]}]}`
	ed, err := ToEditable(json.RawMessage(para))
	if err != nil || len(ed.Kept) != 1 || ed.Markdown != `nice :thumbsup: but \:smile: is typed` {
		t.Fatalf("%q, kept %d, %v", ed.Markdown, len(ed.Kept), err)
	}
	back, _ := json.Marshal(FromMarkdownKept(ed.Markdown, ed.Kept))
	if s := string(back); !strings.Contains(s, `"shortName":":thumbsup:"`) || !strings.Contains(s, `" but :smile: is typed"`) {
		t.Errorf("saved = %s", s)
	}
}

// TestEmojiShows: an emoji Jira names in a way the table doesn't know (a
// skin tone, a custom one) shows as its text.
func TestEmojiShows(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[
	  {"type":"emoji","attrs":{"shortName":":thumbsup::skin-tone-2:","id":"1f44d","text":"👍🏽"}},
	  {"type":"emoji","attrs":{"shortName":":awthanks:","id":"atlassian-awthanks","text":":awthanks:"}},
	  {"type":"emoji","attrs":{"shortName":":grinning:"}}]}]}`
	if got := ToMarkdown(json.RawMessage(doc)); got != "👍🏽:awthanks::grinning:" {
		t.Errorf("shows %q", got)
	}
}

// TestTextEmoji: a plain-text comment's :shortcode: posts as an emoji too.
func TestTextEmoji(t *testing.T) {
	doc, _ := json.Marshal(FromText("done :tada: at 10:30:00 `:x:`", nil))
	got := string(doc)
	if !strings.Contains(got, `{"text":"done ","type":"text"},{"attrs":{"shortName":":tada:","text":"🎉"},"type":"emoji"},{"text":" at 10:30:00 `+"`:x:`"+`","type":"text"}`) {
		t.Errorf("doc = %s", got)
	}
}

// TestEditableRich: tasks, decisions, tables, expands, a list starting
// past 1 and the marks markdown lacks edit as text and come back the same.
func TestEditableRich(t *testing.T) {
	docs := map[string]struct{ adf, md string }{
		"tasks": {`{"type":"doc","content":[{"type":"taskList","attrs":{"localId":"a"},"content":[
		  {"type":"taskItem","attrs":{"localId":"b","state":"TODO"},"content":[{"type":"text","text":"write it"}]},
		  {"type":"taskList","attrs":{"localId":"c"},"content":[{"type":"taskItem","attrs":{"localId":"d","state":"DONE"},"content":[{"type":"text","text":"test it"}]}]},
		  {"type":"taskItem","attrs":{"localId":"e","state":"TODO"},"content":[]}]}]}`,
			"- [ ] write it\n  - [x] test it\n- [ ]"},
		"decision": {`{"type":"doc","content":[{"type":"decisionList","attrs":{"localId":"a"},"content":[
		  {"type":"decisionItem","attrs":{"localId":"b","state":"DECIDED"},"content":[{"type":"text","text":"ship "},{"type":"text","text":"Friday","marks":[{"type":"strong"}]}]}]}]}`,
			"<> ship **Friday**"},
		"table": {`{"type":"doc","content":[{"type":"table","attrs":{"layout":"default"},"content":[
		  {"type":"tableRow","content":[{"type":"tableHeader","attrs":{},"content":[{"type":"paragraph","content":[{"type":"text","text":"a|b","marks":[{"type":"strong"}]}]}]},{"type":"tableHeader","attrs":{},"content":[{"type":"paragraph","content":[]}]}]},
		  {"type":"tableRow","content":[{"type":"tableCell","attrs":{},"content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]},{"type":"paragraph","content":[]}]},{"type":"tableCell","attrs":{},"content":[{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"code"}]}]}]}]}]}]}`,
			"| **a\\|b** |  |\n| --- | --- |\n| 1 | `x` |"},
		"headless table": {`{"type":"doc","content":[{"type":"table","content":[
		  {"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]}]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"2"}]}]}]}]}]}`,
			"|  |  |\n| --- | --- |\n| 1 | 2 |"},
		"expand": {`{"type":"doc","content":[{"type":"expand","attrs":{"title":"Spoilers!"},"content":[{"type":"paragraph","content":[{"type":"text","text":"hidden"}]}]}]}`,
			"<!-- expand: Spoilers! -->\n\nhidden\n\n<!-- /expand -->"},
		"order": {`{"type":"doc","content":[{"type":"orderedList","attrs":{"order":3},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"third"}]}]}]}]}`,
			"3. third"},
		"marks": {`{"type":"doc","content":[{"type":"paragraph","content":[
		  {"type":"text","text":"u","marks":[{"type":"underline"}]},{"type":"text","text":" H"},{"type":"text","text":"2","marks":[{"type":"subsup","attrs":{"type":"sub"}}]},
		  {"type":"text","text":"O "},{"type":"text","text":"hot","marks":[{"type":"strong"},{"type":"textColor","attrs":{"color":"#ff5630"}}]},
		  {"type":"text","text":" ","marks":[{"type":"textColor","attrs":{"color":"#ff5630"}}]},
		  {"type":"text","text":"lit","marks":[{"type":"backgroundColor","attrs":{"color":"#fff0b3"}}]},{"type":"text","text":" <u>raw</u>"}]}]}`,
			`<u>u</u> H<sub>2</sub>O <span style="color:#ff5630">**hot**</span> <span style="background-color:#fff0b3">lit</span> \<u>raw\</u>`},
		"gaps": {`{"type":"doc","content":[{"type":"paragraph","content":[]},{"type":"paragraph","content":[{"type":"text","text":"a"},{"type":"hardBreak"}]},{"type":"paragraph","content":[{"type":"text","text":" "}]},{"type":"paragraph","content":[{"type":"text","text":"| not a table"}]}]}`,
			`a` + "\n\n" + `\| not a table`},
	}
	for name, d := range docs {
		ed, err := ToEditable(json.RawMessage(d.adf))
		if err != nil || len(ed.Kept) != 0 || ed.Markdown != d.md {
			t.Errorf("%s: %v, kept %d:\n%s\nwant\n%s", name, err, len(ed.Kept), ed.Markdown, d.md)
		}
	}
}

// TestEditableContainer: a block with a node markdown can't carry (a
// synced block) edits as its content between block markers, its node put
// back around the edited content on save.
func TestEditableContainer(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"bodiedSyncBlock","attrs":{"resourceId":"r1"},"content":[
	  {"type":"paragraph","content":[{"type":"text","text":"shared"}]},
	  {"type":"panel","attrs":{"panelType":"custom","panelColor":"#abcdef"},"content":[{"type":"paragraph","content":[{"type":"text","text":"tinted"}]}]}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := "<!-- block:1 synced block -->\n\nshared\n\n<!-- block:2 custom panel -->\n\ntinted\n\n<!-- /block -->\n\n<!-- /block -->"
	if ed.Markdown != want {
		t.Fatalf("markdown:\n%s", ed.Markdown)
	}
	out, _ := json.Marshal(FromMarkdownKept(strings.Replace(ed.Markdown, "tinted", "tinted **more**", 1), ed.Kept))
	for _, s := range []string{`"resourceId":"r1"`, `"panelColor":"#abcdef"`, `"text":"more"`} {
		if !strings.Contains(string(out), s) {
			t.Errorf("saved lacks %s: %s", s, out)
		}
	}
}

// TestFromMarkdownRich: tasks and decisions get the ids Jira requires,
// empty ones an empty content rather than null; a table's cells are
// paragraphs.
func TestFromMarkdownRich(t *testing.T) {
	out, _ := json.Marshal(FromMarkdown("- [ ]\n- [X] done\n\n<> yes\n\n| h |\n|---|\n| c |"))
	got := string(out)
	for _, s := range []string{`"state":"TODO"`, `"state":"DONE"`, `"state":"DECIDED"`, `"localId":"`,
		`"type":"tableHeader"`, `"type":"tableCell"`, `"content":[]`} {
		if !strings.Contains(got, s) {
			t.Errorf("lacks %s: %s", s, got)
		}
	}
	if strings.Contains(got, "null") {
		t.Errorf("a null: %s", got)
	}
}

// TestToggleTask: the nth item outside tables flips, the rest of the
// document untouched; a count or state other than shown writes nothing.
func TestToggleTask(t *testing.T) {
	raw := json.RawMessage(`{"type":"doc","version":1,"content":[
	  {"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"taskList","attrs":{"localId":"t"},"content":[{"type":"taskItem","attrs":{"localId":"x","state":"TODO"},"content":[]}]}]}]}]},
	  {"type":"taskList","attrs":{"localId":"a"},"content":[
	    {"type":"taskItem","attrs":{"localId":"b","state":"TODO"},"content":[{"type":"text","text":"one"}]},
	    {"type":"taskList","attrs":{"localId":"c"},"content":[{"type":"taskItem","attrs":{"localId":"d","state":"DONE"},"content":[{"type":"text","text":"two"}]}]}]}]}`)
	doc, err := ToggleTask(raw, 2, 2, false)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(doc)
	if strings.Count(string(out), `"state":"TODO"`) != 3 || !strings.Contains(string(out), `"localId":"d","state":"TODO"`) {
		t.Errorf("toggled = %s", out)
	}
	for _, c := range [][3]int{{2, 3, 0}, {1, 2, 0}, {3, 2, 1}} { // wrong total; already TODO; out of range
		if _, err := ToggleTask(raw, c[0], c[1], c[2] == 1); err == nil {
			t.Errorf("%v: no error", c)
		}
	}
}

// TestToggleTaskNested: a task with tasks under it counts before them, as
// web/jstest/md.test.mjs has the renderer number the same markdown.
func TestToggleTaskNested(t *testing.T) {
	raw, _ := json.Marshal(FromMarkdown("- [ ] parent\n  - [ ] child\n- [ ] last"))
	doc, err := ToggleTask(raw, 1, 3, true)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(doc)
	if got := strings.TrimSpace(ToMarkdown(out)); got != "- [x] parent\n  - [ ] child\n- [ ] last" {
		t.Errorf("toggled = %q", got)
	}
}

// TestEditableInline: mentions, statuses, dates, smart links, cards,
// custom emoji and a coloured table with a header column edit as text
// and save back as the nodes they were; "@Ann" typed as words stays text.
func TestEditableInline(t *testing.T) {
	doc := `{"type":"doc","content":[
	  {"type":"paragraph","content":[{"type":"mention","attrs":{"id":"a1","text":"@Ann Lee","accessLevel":""}},{"type":"text","text":" is "},
	    {"type":"status","attrs":{"text":"Blocked","color":"red","localId":"s"}},{"type":"text","text":" till "},{"type":"date","attrs":{"timestamp":"1790121600000"}},
	    {"type":"text","text":", see "},{"type":"inlineCard","attrs":{"url":"https://x.test/a"}},{"type":"text","text":" "},
	    {"type":"emoji","attrs":{"shortName":":1_one_square_blue:","id":"atlassian-1_one_square_blue","text":":1_one_square_blue:"}},{"type":"text","text":" not @Ann Lee"}]},
	  {"type":"blockCard","attrs":{"url":"https://x.test/b"}},
	  {"type":"table","content":[
	    {"type":"tableRow","content":[{"type":"tableHeader","attrs":{"background":"#deebff"},"content":[{"type":"paragraph","content":[{"type":"text","text":"h"}]}]},{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"i"}]}]}]},
	    {"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"row"}]}]},{"type":"tableCell","attrs":{"background":"#e3fcef"},"content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]}]}]}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := `@Ann Lee is <status color="red">BLOCKED</status> till <date>2026-09-23</date>, see <https://x.test/a> :1_one_square_blue: not \@Ann Lee` + "\n\n" +
		"<!-- card: https://x.test/b -->\n\n" +
		"| <!-- bg:#deebff --> h | i |\n| --- | --- |\n| <!-- th --> row | <!-- bg:#e3fcef --> 1 |"
	if ed.Markdown != want || strings.Contains(ed.Markdown, "keep:") {
		t.Fatalf("markdown:\n%s", ed.Markdown)
	}
	out, _ := json.Marshal(FromMarkdownKept(strings.Replace(ed.Markdown, "BLOCKED", "Unblocked", 1), ed.Kept))
	s := string(out)
	for _, w := range []string{`"id":"a1"`, `"text":"Unblocked"`, `"timestamp":"1790121600000"`, `"type":"inlineCard"`, `"id":"atlassian-1_one_square_blue"`,
		`"text":" not @Ann Lee"`, `"type":"blockCard"`, `"background":"#e3fcef"`} {
		if !strings.Contains(s, w) {
			t.Errorf("saved lacks %s: %s", w, s)
		}
	}
	if strings.Count(s, `"type":"mention"`) != 1 || strings.Count(s, `"type":"tableHeader"`) != 3 || strings.Contains(s, "") {
		t.Errorf("saved = %s", s)
	}
}

// TestBoldItalic: "***x***" is bold and italic, not bold "*x" and a star.
func TestBoldItalic(t *testing.T) {
	out, _ := json.Marshal(FromMarkdown("***both***"))
	if s := string(out); !strings.Contains(s, `"marks":[{"type":"strong"},{"type":"em"}],"text":"both"`) {
		t.Errorf("%s", s)
	}
}

// TestEditableKeepsWhatMarkdownLoses: a sized or wide table edits under a
// <!-- table:N --> marker keeping its layout, a link whose title markdown
// can't write stands kept, rather than saved without those; a default
// table edits plain. A mention elsewhere doesn't make an inline placeholder take
// its paragraph.
func TestEditableKeepsWhatMarkdownLoses(t *testing.T) {
	cell := func(attrs string) string {
		return `{"type":"tableCell","attrs":{` + attrs + `},"content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]}`
	}
	table := func(attrs, cellAttrs string) string {
		return `{"type":"doc","content":[{"type":"table","attrs":{` + attrs + `},"content":[{"type":"tableRow","content":[` + cell(cellAttrs) + `]}]}]}`
	}
	for _, tc := range []struct {
		name, doc string
		marker    string // "" when it edits plain
	}{
		{"default table", table(`"isNumberColumnEnabled":false,"layout":"default","localId":"x"`, `"colspan":1,"rowspan":1`), ""},
		{"current editor's table", table(`"isNumberColumnEnabled":false,"layout":"center","width":760,"displayMode":"default","localId":"x"`, `"colspan":1,"rowspan":1,"colwidth":null`), ""},
		{"fixed table", table(`"layout":"center","displayMode":"fixed"`, ``), "<!-- table:1 layout -->"},
		{"aligned start", table(`"layout":"align-start"`, ``), "<!-- table:1 layout -->"},
		{"wider", table(`"layout":"center","width":1200`, ``), "<!-- table:1 layout -->"},
		{"wide table", table(`"layout":"wide"`, ``), "<!-- table:1 layout -->"},
		{"sized column", table(`"layout":"default"`, `"colwidth":[240]`), "<!-- table:1 column widths -->"},
		{"numbered", table(`"isNumberColumnEnabled":true`, ``), "<!-- table:1 numbered -->"},
		{"link title", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Go","marks":[{"type":"link","attrs":{"href":"https://go.dev","title":"The Go site"}}]}]}]}`, ""},
		{"link title with a quote", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Go","marks":[{"type":"link","attrs":{"href":"https://go.dev","title":"say \"hi\""}}]}]}]}`, "<!-- keep:1"},
	} {
		ed, err := ToEditable(json.RawMessage(tc.doc))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := strings.Contains(ed.Markdown, "<!--"); got != (tc.marker != "") || !strings.Contains(ed.Markdown, tc.marker) {
			t.Errorf("%s: want %q:\n%s", tc.name, tc.marker, ed.Markdown)
		}
	}
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"id":"a1","text":"@Ann"}}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"mediaInline","attrs":{"id":"m1","type":"file"}}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ed.Markdown, "<!-- keep:") || !strings.Contains(ed.Markdown, "see ⟦1") {
		t.Errorf("the mediaInline paragraph should edit with ⟦1⟧:\n%s", ed.Markdown)
	}
}

// TestEditTableShell: a numbered, sized table edits as a pipe table under
// its marker; saved, it keeps its attributes and widths, the widths dropped
// once a column is added, all of it with the marker deleted.
func TestEditTableShell(t *testing.T) {
	cell := func(text string, w int) string {
		return `{"type":"tableCell","attrs":{"colwidth":[` + strconv.Itoa(w) + `]},"content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
	}
	doc := `{"type":"doc","content":[{"type":"table","attrs":{"isNumberColumnEnabled":true,"layout":"wide","localId":"t1"},"content":[` +
		`{"type":"tableRow","content":[` + cell("a", 120) + `,` + cell("b", 300) + `]},` +
		`{"type":"tableRow","content":[` + cell("c", 120) + `,` + cell("d", 300) + `]}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := "<!-- table:1 numbered, column widths, layout -->\n|  |  |\n| --- | --- |\n| a | b |\n| c | d |"
	if ed.Markdown != want {
		t.Fatalf("markdown:\n%s", ed.Markdown)
	}
	save := func(md string) string {
		out, _ := json.Marshal(FromMarkdownKept(md, ed.Kept))
		return string(out)
	}
	s := save(strings.Replace(ed.Markdown, "| c | d |", "| c | d |\n| e | f |", 1))
	if strings.Count(s, `"colwidth":[300]`) != 3 || !strings.Contains(s, `"isNumberColumnEnabled":true`) || !strings.Contains(s, `"layout":"wide"`) || !strings.Contains(s, `"text":"f"`) {
		t.Errorf("a row added: %s", s)
	}
	s = save(strings.NewReplacer("|  |  |", "|  |  |  |", "| --- | --- |", "| --- | --- | --- |", "| a | b |", "| a | b | x |").Replace(ed.Markdown))
	if strings.Contains(s, "colwidth") || !strings.Contains(s, `"isNumberColumnEnabled":true`) {
		t.Errorf("a column added: %s", s)
	}
	s = save(strings.SplitN(ed.Markdown, "\n", 2)[1])
	if strings.Contains(s, "colwidth") || strings.Contains(s, "isNumberColumnEnabled") {
		t.Errorf("marker deleted: %s", s)
	}
	if s := save("<!-- table:1 numbered -->\n\ntext"); strings.Contains(s, "table") || !strings.Contains(s, `"text":"text"`) {
		t.Errorf("table deleted: %s", s)
	}
}

// TestEditTableCellLines: a cell's line breaks edit as <br>, its
// paragraphs as <br><br>, and save as they were; an escaped \<br> is text.
func TestEditTableCellLines(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[` +
		`{"type":"paragraph","content":[{"type":"text","text":"one"},{"type":"hardBreak"},{"type":"text","text":"two"}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"three <br> four"}]}]}]}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil {
		t.Fatal(err)
	}
	if want := `| one<br>two<br><br>three \<br> four |`; !strings.Contains(ed.Markdown, want) || strings.Contains(ed.Markdown, "<!-- keep:") {
		t.Fatalf("want %q in:\n%s", want, ed.Markdown)
	}
	out, _ := json.Marshal(FromMarkdownKept(ed.Markdown, ed.Kept))
	if s := string(out); strings.Count(s, `"type":"paragraph"`) != 2 || strings.Count(s, `"hardBreak"`) != 1 || !strings.Contains(s, `"text":"three \u003cbr\u003e four"`) {
		t.Errorf("saved = %s", s)
	}
}

// TestToMarkdownShowsWhatItCannotEdit: an inline file and macro are named, an
// image's caption shows under it, rather than vanishing from the panel.
func TestToMarkdownShowsWhatItCannotEdit(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"mediaInline","attrs":{"id":"m1"}},{"type":"text","text":" and "},{"type":"inlineExtension","attrs":{"extensionKey":"jira-chart"}}]},` +
		`{"type":"mediaSingle","content":[{"type":"media","attrs":{"alt":"shot.png"}},{"type":"caption","content":[{"type":"text","text":"The new flow"}]}]}]}`
	md := ToMarkdown(json.RawMessage(doc))
	for _, want := range []string{"see _[file]_ and _[jira-chart macro]_", "![shot.png](attachment)", "_The new flow_"} {
		if !strings.Contains(md, want) {
			t.Errorf("no %q in:\n%s", want, md)
		}
	}
	if _, err := ToEditable(json.RawMessage(doc)); err != nil {
		t.Errorf("still editable around them: %v", err)
	}
}

// TestLinkTitleRoundTrip: [text](url "title") edits and saves with its title.
func TestLinkTitleRoundTrip(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Go","marks":[{"type":"link","attrs":{"href":"https://go.dev/a b","title":"The Go site"}}]}]}]}`
	ed, err := ToEditable(json.RawMessage(doc))
	if err != nil || ed.Markdown != `[Go](https://go.dev/a%20b "The Go site")` {
		t.Fatalf("markdown %q, %v", ed.Markdown, err)
	}
	back, _ := json.Marshal(FromMarkdownKept(ed.Markdown, ed.Kept))
	if !strings.Contains(string(back), `"title":"The Go site"`) || !strings.Contains(string(back), `"href":"https://go.dev/a%20b"`) {
		t.Errorf("saved %s", back)
	}
}

// A list indented from its first line once looped forever.
func TestFromMarkdownIndentedListTerminates(t *testing.T) {
	doc := FromMarkdown("<!-- panel:note -->\n - a\n - b\n<!-- /panel -->\n")
	b, _ := json.Marshal(doc)
	if !strings.Contains(string(b), `"text":"b"`) {
		t.Fatalf("items lost: %s", b)
	}
}

func TestCodeBlockInTableCell(t *testing.T) {
	raw := json.RawMessage(`{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"codeBlock","attrs":{"language":"ts"},"content":[{"type":"text","text":"function x() {\n  return a|b;\n}"}]}]}]}]}]}`)
	md := ToMarkdown(raw)
	if want := "`function x() {`<br>`  return a\\|b;`<br>`}`"; !strings.Contains(md, want) {
		t.Errorf("markdown = %q, want it to hold %q", md, want)
	}
}

// TestFingerprint: the same document, keys in another order and spaced out,
// has the same one; another document has another; none and null are the same.
func TestFingerprint(t *testing.T) {
	doc := Fingerprint(json.RawMessage(`{"type":"doc","version":1,"content":[]}`))
	if got := Fingerprint(json.RawMessage(`{ "content":[], "version":1, "type":"doc" }`)); got != doc {
		t.Errorf("key order: %s, want %s", got, doc)
	}
	if Fingerprint(json.RawMessage(`{"type":"doc","version":2,"content":[]}`)) == doc {
		t.Error("another document has the same fingerprint")
	}
	if Fingerprint(nil) != Fingerprint(json.RawMessage("null")) {
		t.Error("no document and null should be the same")
	}
}

// TestCheck: a document passes as it is, an empty one is none, anything else
// is an error.
func TestCheck(t *testing.T) {
	doc := json.RawMessage(`{"type":"doc","version":1,"content":[{"type":"rule"}]}`)
	if got, err := Check(doc); err != nil || string(got) != string(doc) {
		t.Errorf("document: %s, %v", got, err)
	}
	if got, err := Check(json.RawMessage(`{"type":"doc","version":1,"content":[]}`)); err != nil || got != nil {
		t.Errorf("empty: %s, %v", got, err)
	}
	for _, raw := range []string{`{"type":"paragraph"}`, `"text"`, `null`, ``} {
		if _, err := Check(json.RawMessage(raw)); err == nil {
			t.Errorf("%q: no error", raw)
		}
	}
}

// TestReplaceMedia: each picture comes with its name, media id and size, in
// the form that puts it back; other links stay.
func TestReplaceMedia(t *testing.T) {
	md := ToMarkdown(json.RawMessage(`{"type":"doc","content":[
	  {"type":"mediaSingle","attrs":{"layout":"wrap-left","width":320,"widthType":"pixel"},"content":[{"type":"media","attrs":{"id":"a1-b2","alt":"shot [1].png"}}]},
	  {"type":"mediaGroup","content":[{"type":"media","attrs":{"alt":"b.pdf"}}]},
	  {"type":"paragraph","content":[{"type":"text","text":"site","marks":[{"type":"link","attrs":{"href":"https://x.test"}}]}]}]}`))
	var got []Media
	out := ReplaceMedia(md, func(m Media) string {
		got = append(got, m)
		return "![" + m.Name + "](attachment:7" + m.Title + ")"
	})
	want := []Media{{"shot (1).png", "a1-b2", ` "320px wrap-left"`}, {"b.pdf", "", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("media = %+v, want %+v", got, want)
	}
	if want := "![shot (1).png](attachment:7 \"320px wrap-left\")\n\n![b.pdf](attachment:7)\n\n[site](https://x.test)"; out != want {
		t.Errorf("markdown:\n%s\nwant\n%s", out, want)
	}
}
