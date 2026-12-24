package web

import (
	"cmp"
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestBrowser runs browsertest/index.html, the editor and viewer at work, in
// a headless Chrome: $CHROME, or one in the PATH. CI must have one.
func TestBrowser(t *testing.T) {
	chrome := os.Getenv("CHROME")
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chrome-headless-shell"} {
		if p, err := exec.LookPath(name); err == nil {
			chrome = cmp.Or(chrome, p)
		}
	}
	if chrome == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("no Chrome")
		}
		t.Skip("no Chrome: set $CHROME")
	}
	mux := http.NewServeMux()
	mux.Handle("/adf/", http.StripPrefix("/adf/", http.FileServerFS(FS)))
	mux.Handle("/", http.FileServer(http.Dir("browsertest")))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, chrome, "--headless", "--no-sandbox", "--disable-gpu", "--user-data-dir="+t.TempDir(),
		"--virtual-time-budget=20000", "--dump-dom", srv.URL+"/").Output()
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)<pre id="result">(.*?)</pre>`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no result in the page:\n%s", out)
	}
	if res := html.UnescapeString(string(m[1])); !strings.HasPrefix(res, "ok ") {
		t.Error(res)
	} else {
		t.Log(res)
	}
}
