// Command example shows one document three ways: read from ADF, drawn from
// markdown, and in the editor, with the markdown it would save beside it.
//
//	go run ./example    # http://127.0.0.1:8090
package main

import (
	_ "embed"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/cornedor/adf"
	"github.com/cornedor/adf/emoji"
	"github.com/cornedor/adf/web"
)

//go:embed index.html
var page []byte

//go:embed doc.json
var doc []byte

func main() {
	http.Handle("GET /adf/", http.StripPrefix("/adf/", http.FileServerFS(web.FS)))
	http.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
	})
	http.HandleFunc("GET /doc", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(doc)
	})
	http.HandleFunc("GET /emoji", func(w http.ResponseWriter, r *http.Request) {
		type found struct{ Name, Glyph string }
		out := []found{}
		for _, name := range emoji.Names() {
			if strings.Contains(name, r.FormValue("q")) && len(out) < 8 {
				out = append(out, found{name, emoji.Glyph(name)})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	// A document in, its markdown out; and the way back.
	http.HandleFunc("POST /markdown", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, adf.ToMarkdown(raw))
	})
	http.HandleFunc("POST /adf", func(w http.ResponseWriter, r *http.Request) {
		md, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(adf.FromMarkdown(string(md)))
	})
	log.Print("http://127.0.0.1:8090")
	log.Fatal(http.ListenAndServe("127.0.0.1:8090", nil))
}
