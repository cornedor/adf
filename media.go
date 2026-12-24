package adf

import (
	"regexp"
	"strconv"
	"strings"
)

// MediaRef is the placeholder target ToMarkdown writes for a picture or file,
// its media id after it: ![name](attachment#mediaID "size"). ReplaceMedia
// swaps it for one that can be drawn.
const MediaRef = "attachment"

// MediaScheme prefixes a Media Services file id in a markdown image target;
// FromMarkdown makes such a line, ![name](media:ID), a picture.
const MediaScheme = "media:"

// EscapeAlt keeps a file name from closing the markdown image early.
func EscapeAlt(s string) string {
	return strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(s)
}

// Media is a picture or file as ToMarkdown writes it.
type Media struct {
	Name  string // its file name, as EscapeAlt has it
	ID    string // its Media Services file id, "" when it has none
	Title string // its size and place as a markdown title, quoted, with a space before it; "" for the default
}

var mediaImage = regexp.MustCompile(`!\[([^\]\n]*)\]\(` + MediaRef + `(?:#([0-9a-fA-F-]{1,64}))?((?: "[^"\n]*")?)\)`)

// ReplaceMedia puts replace's markdown in the place of each picture and file
// ToMarkdown wrote in md. "![" + m.Name + "](attachment:" + id + m.Title + ")"
// is what the web renderer's attachment option draws.
func ReplaceMedia(md string, replace func(m Media) string) string {
	if !strings.Contains(md, "]("+MediaRef) {
		return md
	}
	return mediaImage.ReplaceAllStringFunc(md, func(s string) string {
		m := mediaImage.FindStringSubmatch(s)
		return replace(Media{Name: m[1], ID: m[2], Title: m[3]})
	})
}

// mediaIDRe is a media file id as a markdown image target may carry it.
var mediaIDRe = regexp.MustCompile(`^[0-9a-fA-F-]{1,64}$`)

var mediaLayout = regexp.MustCompile(`^[a-z-]{1,20}$`)

// mediaTitle is a mediaSingle's width and layout as a markdown image title
// ( "320px wrap-left", "50%"), "" when it is the default: as wide as it
// is, centred.
func mediaTitle(attrs map[string]any) string {
	var parts []string
	if w, ok := attrs["width"].(float64); ok && w > 0 {
		if t, _ := attrs["widthType"].(string); t == "pixel" {
			parts = append(parts, strconv.Itoa(int(w))+"px")
		} else {
			parts = append(parts, strconv.FormatFloat(min(w, 100), 'f', -1, 64)+"%")
		}
	}
	if l, _ := attrs["layout"].(string); l != "" && l != "center" && mediaLayout.MatchString(l) {
		parts = append(parts, l)
	}
	if len(parts) == 0 {
		return ""
	}
	return ` "` + strings.Join(parts, " ") + `"`
}
