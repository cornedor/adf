// Package emoji maps emoji shortcodes, as in :rocket:, to their glyphs and back.
//
// The table holds the names Mattermost's web client knows (table_gen.go says
// which commit's emoji.json it was read from), skin tones and genders
// included, so a glyph is the one that client draws.
package emoji

import (
	"strings"
	"sync"
)

// vs16 is the emoji variation selector (U+FE0F): presentational, and present
// on one side of a comparison as often as not, so reverse lookups fall back to
// matching without it.
const vs16 = "️"

var (
	once      sync.Once
	glyphs    map[string]string // shortcode -> glyph
	canonical map[string]string // glyph -> canonical shortcode
)

// build fills the lookup maps from the generated table. Deferred to first use
// so a program that never draws one doesn't pay for it.
func build() {
	once.Do(func() {
		glyphs = make(map[string]string, len(names))
		canonical = make(map[string]string, len(entries))
		for _, e := range entries {
			glyphs[e.name] = e.glyph
			for _, a := range e.aliases {
				glyphs[a] = e.glyph
			}
			canonical[e.glyph] = e.name
		}
		// A second pass for the VS16-less spelling, so it never displaces a
		// glyph that owns that exact sequence itself.
		for _, e := range entries {
			if bare := strings.ReplaceAll(e.glyph, vs16, ""); bare != e.glyph {
				if _, taken := canonical[bare]; !taken {
					canonical[bare] = e.name
				}
			}
		}
	})
}

// Glyph returns the unicode glyph for a bare shortcode (no colons), or "" when
// the table doesn't know the name. Names match case-insensitively.
func Glyph(name string) string {
	build()
	if g, ok := glyphs[name]; ok {
		return g
	}
	return glyphs[strings.ToLower(name)]
}

// Names returns every shortcode in the table, sorted, aliases included. The
// slice is shared and must not be modified: a picker walks it on every
// keystroke, so it is deliberately not copied.
func Names() []string { return names }

// Name maps a glyph back to its canonical shortcode, tolerating a missing or
// extra variation selector.
func Name(glyph string) (string, bool) {
	build()
	if n, ok := canonical[glyph]; ok {
		return n, true
	}
	n, ok := canonical[strings.ReplaceAll(glyph, vs16, "")]
	return n, ok
}

// SourceRef is the mattermost/mattermost commit the table was generated from.
func SourceRef() string { return sourceRef }
