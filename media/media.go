// Package media finds and serves the files a Jira document shows.
//
// A document names a file by its Media Services id, which Jira's API gives for
// no attachment: only the redirect of an attachment's content tells it. So to
// show the picture of a media node, a server looks among the attachments of
// the issue for the one with that id, and passes its content on:
//
//	var ids media.IDs // kept: each attachment is asked once
//
//	id, err := ids.Find(ctx, get, attachmentIDs, mediaID)
//	// … GET media.ContentPath(id) on the site, redirects followed …
//	err = media.Serve(w, resp.Body, filename, 16<<20)
//
// Find looks only at the attachments it is given, so a page can't read the
// files of another issue through it.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/cornedor/adf"
)

// Ref is a file as a document names it.
type Ref struct {
	ID     string // its Media Services id
	Name   string // its file name or alt text, often empty
	Inline bool   // in a line of text (mediaInline), else a block of its own
}

// Refs are the files docs show, in order. None means there is nothing to ask
// Jira.
func Refs(docs ...json.RawMessage) []Ref {
	var out []Ref
	var walk func(n adf.Node)
	walk = func(n adf.Node) {
		if n.Type == "media" || n.Type == "mediaInline" {
			id, _ := n.Attrs["id"].(string)
			name, _ := n.Attrs["alt"].(string)
			out = append(out, Ref{ID: id, Name: name, Inline: n.Type == "mediaInline"})
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	for _, doc := range docs {
		var n adf.Node
		if bytes.Contains(doc, []byte(`"media`)) && json.Unmarshal(doc, &n) == nil {
			walk(n)
		}
	}
	return out
}

// Get does a GET of path on the Jira site, signed in, and answers a redirect
// as it is: with an http.Client from NoRedirect.
type Get func(ctx context.Context, path string) (*http.Response, error)

// NoRedirect is a copy of c that answers a redirect instead of following it.
func NoRedirect(c *http.Client) *http.Client {
	out := *c
	out.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &out
}

// ContentPath is where Jira has the content of an attachment. It redirects to
// Media Services, with a signature in the link: that host needs no sign-in and
// must not get Jira's. An http.Client leaves the Authorization header out there
// by itself, a header of another name not.
func ContentPath(attachmentID string) string {
	return "/rest/api/3/attachment/content/" + url.PathEscape(attachmentID)
}

// ErrNotFound: none of the attachments is the file.
var ErrNotFound = errors.New("no attachment is this file")

// IDs knows the Media Services id of attachments. One never changes, so each
// is asked once, also when callers want it at the same time. The zero value is
// ready; use one for each Jira site.
type IDs struct {
	mu     sync.Mutex
	known  map[string]string // by attachment id
	flying map[string]*lookup
}

// lookup is a question on its way; id and the rest are set once done closes.
type lookup struct {
	done chan struct{}
	id   string
	err  error
	left bool // its caller went away, so err says nothing of the attachment
}

// atOnce is how many attachments are asked at a time.
const atOnce = 4

var file = regexp.MustCompile(`/file/([0-9a-fA-F-]{36})/`)

// Of is the Media Services id of an attachment, for a media node of it.
func (s *IDs) Of(ctx context.Context, get Get, attachmentID string) (string, error) {
	for {
		s.mu.Lock()
		if id, ok := s.known[attachmentID]; ok {
			s.mu.Unlock()
			return id, nil
		}
		l, asked := s.flying[attachmentID]
		if !asked {
			l = &lookup{done: make(chan struct{}), left: true}
			if s.flying == nil {
				s.flying = map[string]*lookup{}
			}
			s.flying[attachmentID] = l
		}
		s.mu.Unlock()
		if !asked {
			return s.look(ctx, get, attachmentID, l)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-l.done:
		}
		if !l.left {
			return l.id, l.err
		}
	}
}

// look asks Jira, and tells the callers waiting on l.
func (s *IDs) look(ctx context.Context, get Get, attachmentID string, l *lookup) (string, error) {
	defer func() { // also when get panics
		s.mu.Lock()
		defer s.mu.Unlock()
		if l.id != "" {
			if s.known == nil {
				s.known = map[string]string{}
			}
			s.known[attachmentID] = l.id
		}
		delete(s.flying, attachmentID)
		close(l.done)
	}()
	l.id, l.err = ask(ctx, get, attachmentID)
	l.left = l.err != nil && ctx.Err() != nil
	return l.id, l.err
}

func ask(ctx context.Context, get Get, attachmentID string) (string, error) {
	resp, err := get(ctx, ContentPath(attachmentID))
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	m := file.FindStringSubmatch(resp.Header.Get("Location"))
	if m == nil {
		return "", fmt.Errorf("attachment %s: no media id (%s)", attachmentID, resp.Status)
	}
	return m[1], nil
}

func (s *IDs) cached(attachmentID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.known[attachmentID]
	return id, ok
}

// All is the Media Services id of each attachment, by attachment id. The error
// is of the ones left out.
func (s *IDs) All(ctx context.Context, get Get, attachmentIDs []string) (map[string]string, error) {
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		errs []error
		out  = map[string]string{}
		sem  = make(chan struct{}, atOnce)
	)
	for _, at := range attachmentIDs {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			id, err := s.Of(ctx, get, at)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
			} else {
				out[at] = id
			}
		})
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

// Find is the attachment, of the ones given, that is the file mediaID. The
// error is ErrNotFound, or why some could not be asked.
func (s *IDs) Find(ctx context.Context, get Get, attachmentIDs []string, mediaID string) (string, error) {
	for _, at := range attachmentIDs {
		if id, ok := s.cached(at); ok && strings.EqualFold(id, mediaID) {
			return at, nil
		}
	}
	all, err := s.All(ctx, get, attachmentIDs)
	for at, id := range all {
		if strings.EqualFold(id, mediaID) {
			return at, nil
		}
	}
	if err != nil {
		return "", err
	}
	return "", ErrNotFound
}

// InlineImage: contentType is a picture a browser may show as part of a page.
// An SVG is not, as it can hold scripts.
func InlineImage(contentType string) bool {
	typ, _, _ := strings.Cut(contentType, ";")
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp":
		return true
	}
	return false
}

// Headers sets the headers to answer a file with, so that a browser never runs
// what is in it. head is its first 512 bytes or more: they tell the type, not
// Jira or the name. A picture shows; anything else, and all with download, is
// saved as name. Caching is up to the caller.
func Headers(h http.Header, head []byte, name string, download bool) {
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	if typ := http.DetectContentType(head); InlineImage(typ) && !download {
		h.Set("Content-Type", typ)
		return
	}
	h.Set("Content-Type", "application/octet-stream")
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\':
			return '_'
		case r < ' ' || r == 0x7f:
			return -1
		}
		return r
	}, name)
	if name == "" {
		h.Set("Content-Disposition", "attachment")
		return
	}
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

// ErrTooLarge: the file is over the limit.
var ErrTooLarge = errors.New("the file is too large")

// Serve answers a file of at most limit bytes, with Headers. On ErrTooLarge or
// a failed read nothing is written yet, so the caller can answer the error.
func Serve(w http.ResponseWriter, body io.Reader, name string, limit int64) error {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return ErrTooLarge
	}
	Headers(w.Header(), data, name, false)
	_, _ = w.Write(data) // the reader left: nothing to answer
	return nil
}
