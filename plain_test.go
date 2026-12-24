package adf

import (
	"encoding/json"
	"testing"
)

func TestToPlainMarkdown(t *testing.T) {
	const x = `{"type":"text","text":"x"}`
	p := func(inline string) string { return `{"type":"paragraph","content":[` + inline + `]}` }
	for _, tt := range []struct{ name, blocks, want string }{
		{"marks", p(`{"type":"text","text":"a","marks":[{"type":"strong"},{"type":"textColor","attrs":{"color":"#ff0000"}},{"type":"underline"}]}`), "**a**"},
		{"status and date", p(`{"type":"status","attrs":{"text":"done","color":"green"}},{"type":"text","text":" "},{"type":"date","attrs":{"timestamp":"1767225600000"}}`), "DONE 2026-01-01"},
		{"cards", p(`{"type":"inlineCard","attrs":{"url":"https://x.test/a"}}`) + `,{"type":"blockCard","attrs":{"url":"https://x.test/b c"}}`, "https://x.test/a\n\nhttps://x.test/b%20c"},
		{"file in the line", p(x + `,{"type":"mediaInline","attrs":{"id":"0a-1b"}}`), "x[file]"},
		{"panel", `{"type":"panel","attrs":{"panelType":"info"},"content":[` + p(x) + `]}`, "x"},
		{"expand", `{"type":"expand","attrs":{"title":"More"},"content":[` + p(x) + `]}`, "**More**\n\nx"},
		{"columns", `{"type":"layoutSection","content":[{"type":"layoutColumn","attrs":{"width":50},"content":[` + p(x) + `]}]}`, "x"},
		{"decision", `{"type":"decisionList","content":[{"type":"decisionItem","content":[` + x + `]}]}`, "- x"},
		{"tasks", `{"type":"taskList","content":[{"type":"taskItem","attrs":{"state":"DONE"},"content":[` + x + `]}]}`, "- [x] x"},
		{"tasks of blocks", `{"type":"taskList","content":[{"type":"blockTaskItem","attrs":{"state":"TODO"},"content":[` + p(x) + `,` + p(x) + `]},` + p(x) + `]}`, "- [ ] x\n\n  x\n- x"},
		{"picture", `{"type":"mediaSingle","content":[{"type":"media","attrs":{"id":"1-2","alt":"a.png"}},{"type":"caption","content":[` + x + `]}]}`, "*[a.png]*\n\nx"},
		{"table", `{"type":"table","content":[
			{"type":"tableRow","content":[{"type":"tableHeader","content":[` + p(x) + `]},{"type":"tableHeader","content":[` + p(x) + `]}]},
			{"type":"tableRow","content":[{"type":"tableHeader","attrs":{"background":"#ff0000"},"content":[` + p(x+`,{"type":"hardBreak"},{"type":"text","text":"y|\nz"}`) + `,` + p(x) + `]},
				{"type":"tableCell","content":[{"type":"codeBlock","content":[{"type":"text","text":"a\nb"}]}]}]}]}`,
			"| x | x |\n| --- | --- |\n| x y\\| z x | `a` `b` |"},
		{"table without a header", `{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[` + p(x) + `]},{"type":"tableCell","content":[]}]}]}`,
			"|  |  |\n| --- | --- |\n| x |  |"},
		{"spaces and marks", p(`{"type":"text","text":"Note: ","marks":[{"type":"strong"}]},{"type":"text","text":"a ` + "`b`" + `","marks":[{"type":"code"}]}`), "**Note:** `` a `b` ``"},
		{"marks that end alike", p(`{"type":"text","text":"Status: ","marks":[{"type":"strong"}]},{"type":"text","text":"red","marks":[{"type":"strong"},{"type":"textColor","attrs":{"color":"#f00"}}]},{"type":"text","text":".","marks":[{"type":"strong"}]}`), "**Status:** **red.**"},
		{"empty nested item", `{"type":"bulletList","content":[{"type":"listItem","content":[` + p(x) + `,{"type":"bulletList","content":[{"type":"listItem","content":[` + p("") + `]}]}]}]}`, "- x\n\n  -"},
		{"emoji and line break", p(`{"type":"emoji","attrs":{"shortName":":rocket:"}},{"type":"hardBreak"},` + x), "🚀  \nx"},
		{"heading on one line", `{"type":"heading","attrs":{"level":3},"content":[` + x + `,{"type":"hardBreak"},` + x + `]}`, "### x x"},
		{"numbered", `{"type":"orderedList","content":[
			{"type":"listItem","content":[` + p(x) + `,{"type":"orderedList","content":[{"type":"listItem","content":[` + p(x) + `]},{"type":"listItem","content":[` + p(x) + `]}]}]},
			{"type":"listItem","content":[` + p(x) + `,` + p(x) + `,{"type":"codeBlock","content":[{"type":"text","text":"a\nb"}]}]}]}`,
			"1. x\n   1. x\n   2. x\n2. x\n\n   x\n\n   ```\n   a\n   b\n   ```"},
		{"nested tasks", `{"type":"taskList","content":[{"type":"taskItem","content":[` + x + `]},{"type":"taskList","content":[{"type":"taskItem","content":[` + x + `]}]}]}`, "- [ ] x\n  - [ ] x"},
		{"quote", `{"type":"blockquote","content":[` + p(x) + `,` + p(x) + `]}`, "> x\n> \n> x"},
		{"nested", `{"type":"bulletList","attrs":{"lanewayTree":{"open":1}},"content":[{"type":"listItem","content":[` + p(`{"type":"mention","attrs":{"text":"@Ada"}}`) + `]}]}`, "- @Ada"},
	} {
		if got := ToPlainMarkdown(json.RawMessage(`{"type":"doc","version":1,"content":[` + tt.blocks + `]}`)); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
	if got := ToPlainMarkdown(nil); got != "" {
		t.Errorf("nil: %q", got)
	}
}
