package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

func TestRefs(t *testing.T) {
	doc := json.RawMessage(`{"type":"doc","content":[
		{"type":"mediaSingle","content":[{"type":"media","attrs":{"id":"a","alt":"shot.png"}}]},
		{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"mediaInline","attrs":{"id":"b"}}]}]}`)
	got := Refs(nil, doc, json.RawMessage(`null`), json.RawMessage(`{"type":"doc","content":[{"type":"text","text":"\"media\""}]}`), json.RawMessage(`"media`))
	if want := []Ref{{ID: "a", Name: "shot.png"}, {ID: "b", Inline: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func uuid(n string) string { return fmt.Sprintf("%08s-0000-4000-8000-000000000000", n) }

// jira redirects attachment n to the file uuid(n), as Jira does; 9 fails.
func jira(t *testing.T) (Get, *atomic.Int32, *atomic.Int32) {
	var asked, busy, most atomic.Int32
	media := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") }))
	t.Cleanup(media.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if n := busy.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer busy.Add(-1)
		id := strings.TrimPrefix(r.URL.Path, "/rest/api/3/attachment/content/")
		if id == "9" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		http.Redirect(w, r, media.URL+"/file/"+uuid(id)+"/binary?token=x", http.StatusSeeOther)
	}))
	t.Cleanup(srv.Close)
	client := NoRedirect(srv.Client())
	return func(ctx context.Context, path string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		if err != nil {
			return nil, err
		}
		return client.Do(req)
	}, &asked, &most
}

func TestFind(t *testing.T) {
	get, asked, most := jira(t)
	var ids IDs
	many := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	for range 2 {
		if at, err := ids.Find(t.Context(), get, many, strings.ToUpper(uuid("7"))); at != "7" || err != nil {
			t.Fatalf("got %q, %v", at, err)
		}
	}
	if _, err := ids.Find(t.Context(), get, many, uuid("77")); !errors.Is(err, ErrNotFound) {
		t.Errorf("another issue's file: %v", err)
	}
	if n := asked.Load(); n != 8 {
		t.Errorf("asked Jira %d times, want each attachment once", n)
	}
	if n := most.Load(); n > atOnce {
		t.Errorf("%d at a time", n)
	}
	// One that can't be asked does not hide the others, and is not taken for a missing file.
	if at, err := ids.Find(t.Context(), get, []string{"9", "10"}, uuid("10")); at != "10" || err != nil {
		t.Errorf("got %q, %v", at, err)
	}
	if _, err := ids.Find(t.Context(), get, []string{"9"}, uuid("1")); err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "429") {
		t.Errorf("a refused one: %v", err)
	}
}

func TestAtTheSameTime(t *testing.T) {
	get, asked, _ := jira(t)
	hold := make(chan struct{})
	slow := func(ctx context.Context, path string) (*http.Response, error) {
		select {
		case <-hold:
			return get(ctx, path)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	findAll := func(ids *IDs, n int, ctx context.Context) chan error {
		errs := make(chan error, n)
		for range n {
			go func() {
				at, err := ids.Find(ctx, slow, []string{"1", "2"}, uuid("2"))
				if err == nil && at != "2" {
					err = fmt.Errorf("found %q", at)
				}
				errs <- err
			}()
		}
		return errs
	}
	flying := func(ids *IDs) int { ids.mu.Lock(); defer ids.mu.Unlock(); return len(ids.flying) }

	var ids IDs
	gone, leave := context.WithCancel(t.Context())
	first := findAll(&ids, 1, gone)
	for flying(&ids) < 2 {
		time.Sleep(time.Millisecond)
	}
	rest := findAll(&ids, 6, t.Context())
	// One who waits can leave, and one who asked leaves the question to the others.
	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := <-findAll(&ids, 1, short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a waiting caller that left: %v", err)
	}
	leave()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("the first caller, that left: %v", err)
	}
	close(hold)
	for range 6 {
		if err := <-rest; err != nil {
			t.Error(err)
		}
	}
	if n := asked.Load(); n != 2 {
		t.Errorf("asked Jira %d times for 2 attachments", n)
	}
	if n := flying(&ids); n != 0 {
		t.Errorf("%d questions left behind", n)
	}
}

func TestServe(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 600)
	for _, c := range []struct{ name, body, typ, disposition string }{
		{"a.png", png, "image/png", ""},
		{"a.png", "<html><script>1</script>", "application/octet-stream", `attachment; filename=a.png`},
		{"a.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`, "application/octet-stream", `attachment; filename=a.svg`},
		{"../é\r\nX: 1.txt", "text", "application/octet-stream", `attachment; filename*=utf-8''.._%C3%A9X%3A%201.txt`},
		{"", "text", "application/octet-stream", "attachment"},
	} {
		w := httptest.NewRecorder()
		if err := Serve(w, strings.NewReader(c.body), c.name, 1000); err != nil {
			t.Fatal(err)
		}
		h := w.Header()
		if h.Get("Content-Type") != c.typ || h.Get("Content-Disposition") != c.disposition || w.Body.String() != c.body {
			t.Errorf("%q: %v", c.name, h)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%q can run: %v", c.name, h)
		}
	}
	for _, c := range []struct {
		body io.Reader
		want error
	}{{strings.NewReader(png), ErrTooLarge}, {iotest.ErrReader(io.ErrUnexpectedEOF), io.ErrUnexpectedEOF}} {
		w := httptest.NewRecorder()
		if err := Serve(w, c.body, "a.png", 100); !errors.Is(err, c.want) || w.Body.Len() > 0 || len(w.Header()) > 0 {
			t.Errorf("%v: %v, wrote %d bytes, %v", c.want, err, w.Body.Len(), w.Header())
		}
	}
}
