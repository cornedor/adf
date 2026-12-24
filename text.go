package adf

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cornedor/emoji"
)

// Mention names a user to ping: a real mention node is the only form Jira
// notifies on, plain "@name" text is not.
type Mention struct {
	AccountID   string
	DisplayName string
}

// FromText builds a minimal ADF document from plain text for posting a
// comment (the inverse of ToMarkdown, much narrower). Blank lines separate
// paragraphs; single newlines within a paragraph become hardBreaks; a web
// address becomes a link and a known :shortcode: an emoji; a run of
// lines beginning with ">" becomes a blockquote (so a quoted reply renders as
// one). When mention is non-nil a real mention node — the only form Jira
// notifies on — plus a space is prepended to the first body paragraph, or
// added as its own trailing paragraph when the body is empty or only a quote.
func FromText(text string, mention *Mention) map[string]any {
	blocks := parseTextBlocks(text)
	if mention != nil {
		nodes := []any{
			map[string]any{
				"type":  "mention",
				"attrs": map[string]any{"id": mention.AccountID, "text": "@" + mention.DisplayName},
			},
			map[string]any{"type": "text", "text": " "},
		}
		blocks = prependMention(blocks, nodes)
	}
	if len(blocks) == 0 {
		// Jira rejects an empty doc; a single space keeps it valid.
		blocks = []any{paragraphNode([]string{" "})}
	}
	doc := map[string]any{"type": "doc", "version": 1, "content": blocks}
	splitTexts(doc, splitLinks)
	splitTexts(doc, splitEmoji)
	return doc
}

// What a web address goes on to: a space of any kind, <, > or ".
var bareURL = regexp.MustCompile(`\bhttps?://[^\s\v\p{Z}\x{FEFF}<>"]+`)

// splitLinks cuts text into text and links, one per web address in it.
func splitLinks(text string) []any {
	var out []any
	from := 0
	for _, m := range bareURL.FindAllStringIndex(text, -1) {
		url := trimURL(text[m[0]:m[1]])
		if _, rest, _ := strings.Cut(url, "://"); strings.Trim(rest, "/") == "" {
			continue
		}
		if m[0] > from {
			out = append(out, map[string]any{"type": "text", "text": text[from:m[0]]})
		}
		from = m[0] + len(url)
		out = append(out, map[string]any{"type": "text", "text": url,
			"marks": []any{map[string]any{"type": "link", "attrs": map[string]any{"href": url}}}})
	}
	if from < len(text) {
		out = append(out, map[string]any{"type": "text", "text": text[from:]})
	}
	return out
}

// trimURL takes off what belongs to the sentence around an address: marks at
// its end, and a closing bracket it did not open. web/js/links.js does the same.
func trimURL(url string) string {
	url, _, _ = strings.Cut(url, "](") // [a](b)
	extra := map[rune]int{}
	for closing, opening := range map[rune]string{')': "(", ']': "[", '}': "{"} {
		extra[closing] = strings.Count(url, string(closing)) - strings.Count(url, opening)
	}
	for {
		r, n := utf8.DecodeLastRuneInString(url)
		if extra[r] > 0 {
			extra[r]--
		} else if !strings.ContainsRune(".,;:!?'*_`”’…", r) {
			return url
		}
		url = url[:len(url)-n]
	}
}

// splitEmoji cuts text into text and emoji nodes, one per :shortcode: the
// emoji table knows.
func splitEmoji(text string) []any {
	var out []any
	from := 0
	for i := 0; i < len(text); i++ {
		short, n, ok := emojiAt(text, i)
		if !ok {
			continue
		}
		if i > from {
			out = append(out, map[string]any{"type": "text", "text": text[from:i]})
		}
		out = append(out, map[string]any{"type": "emoji", "attrs": map[string]any{"shortName": short, "text": emoji.Glyph(short[1 : len(short)-1])}})
		i += n - 1
		from = i + 1
	}
	if from < len(text) {
		out = append(out, map[string]any{"type": "text", "text": text[from:]})
	}
	return out
}

// parseTextBlocks splits plain text into ADF block nodes (paragraphs and
// blockquotes), grouping consecutive ">" lines into a single blockquote.
func parseTextBlocks(text string) []any {
	var blocks []any
	var para, quote []string

	flushPara := func() {
		if len(para) > 0 {
			blocks = append(blocks, paragraphNode(para))
			para = nil
		}
	}
	flushQuote := func() {
		if len(quote) > 0 {
			blocks = append(blocks, map[string]any{
				"type":    "blockquote",
				"content": []any{paragraphNode(quote)},
			})
			quote = nil
		}
	}

	for _, ln := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(ln, ">"):
			flushPara()
			quote = append(quote, strings.TrimPrefix(strings.TrimPrefix(ln, ">"), " "))
		case strings.TrimSpace(ln) == "":
			flushPara()
			flushQuote()
		default:
			flushQuote()
			para = append(para, ln)
		}
	}
	flushPara()
	flushQuote()
	return blocks
}

// paragraphNode builds a paragraph node whose lines are joined by hardBreaks.
func paragraphNode(lines []string) map[string]any {
	var content []any
	for i, ln := range lines {
		if i > 0 {
			content = append(content, map[string]any{"type": "hardBreak"})
		}
		if ln != "" {
			content = append(content, map[string]any{"type": "text", "text": ln})
		}
	}
	if len(content) == 0 {
		content = append(content, map[string]any{"type": "text", "text": " "})
	}
	return map[string]any{"type": "paragraph", "content": content}
}

// prependMention inserts nodes at the start of the first paragraph block, so a
// reply's @mention sits with the author's own text. When there's no paragraph
// (e.g. the body is only a quote) it appends a paragraph carrying just nodes.
func prependMention(blocks []any, nodes []any) []any {
	for i, blk := range blocks {
		m, ok := blk.(map[string]any)
		if !ok || m["type"] != "paragraph" {
			continue
		}
		content, _ := m["content"].([]any)
		m["content"] = append(append([]any{}, nodes...), content...)
		blocks[i] = m
		return blocks
	}
	return append(blocks, map[string]any{"type": "paragraph", "content": nodes})
}

// LinkMentions turns each "@Name" in the document's text into a mention of
// that person: the longest name that fits, so "@Ada Lovelace" wins over "@Ada",
// and only a whole one, so "@Adam" is not Ada.
func LinkMentions(node map[string]any, ms []Mention) {
	if len(ms) == 0 {
		return
	}
	ms = slices.Clone(ms)
	slices.SortFunc(ms, func(a, b Mention) int { return len(b.DisplayName) - len(a.DisplayName) })
	splitTexts(node, func(text string) []any { return splitMentions(text, ms) })
}

// splitMentions cuts text into text and mention nodes. ms has the longest names
// first.
func splitMentions(text string, ms []Mention) []any {
	var out []any
	from := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '@' || i > from && wordEnds(text[from:i]) {
			continue
		}
		for _, m := range ms {
			rest, ok := strings.CutPrefix(text[i+1:], m.DisplayName)
			if !ok || m.DisplayName == "" || wordGoesOn(rest) {
				continue
			}
			if i > from {
				out = append(out, map[string]any{"type": "text", "text": text[from:i]})
			}
			out = append(out, map[string]any{"type": "mention", "attrs": map[string]any{"id": m.AccountID, "text": "@" + m.DisplayName}})
			from = len(text) - len(rest)
			i = from - 1
			break
		}
	}
	if from < len(text) {
		out = append(out, map[string]any{"type": "text", "text": text[from:]})
	}
	return out
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordEnds: an @ after s is in a word, as in a mail address.
func wordEnds(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return isWord(r)
}

// wordGoesOn: a name before s is only the start of another one, as Ada is of
// Adam, and Jan of Jan-Willem.
func wordGoesOn(s string) bool {
	r, n := utf8.DecodeRuneInString(s)
	if r == '-' {
		r, _ = utf8.DecodeRuneInString(s[n:])
	}
	return isWord(r) || unicode.IsMark(r)
}
