// Package web is the browser half: ES modules that draw Jira content and edit
// it, their stylesheets and the ProseMirror they stand on, with no build step.
//
// Serve FS under one path, so its relative imports hold:
//
//	mux.Handle("/adf/", http.StripPrefix("/adf/", http.FileServerFS(web.FS)))
//
// js/md.js draws the markdown adf.ToMarkdown writes, js/rte.js shows or edits
// an ADF document itself, js/host.js takes what only the page knows.
package web

import "embed"

// FS holds js/, css/ and third_party/.
//
//go:embed js css third_party
var FS embed.FS
