# adf

Reads, draws and edits the Atlassian Document Format (ADF), the JSON that Jira
and Confluence keep descriptions, comments and pages in.

- **Go**: ADF to markdown and back. What markdown can't say is written as comments
  and tags, and a block that would not survive an edit is kept as it was.
- **Browser**: that markdown drawn as Jira shows it, and a visual editor on the
  document itself. Plain ES modules embedded in the Go package, no build step.

This is an independent project. It is not affiliated with, endorsed by or
sponsored by Atlassian. Atlassian, Jira and Confluence are trademarks of
Atlassian.

## Go

```sh
go get github.com/cornedor/adf
```

```go
md := adf.ToMarkdown(raw)            // raw is the ADF JSON from the API: markdown to read
doc := adf.FromMarkdown("**Hello**") // a new document, ready to marshal and send
```

`ToMarkdown` writes the tags and markers in the table below, for a renderer that
knows them. For any other, `ToPlainMarkdown` writes only common markdown.
Neither escapes what people typed: a renderer that lets HTML or `javascript:`
links through needs its output sanitised.

To edit a document that exists, keep what markdown has no words for. Pictures,
columns and macros would be lost by way of `ToMarkdown`:

```go
e, err := adf.ToEditable(raw)              // e.Markdown to edit, e.Kept beside it
doc := adf.FromMarkdownKept(edited, e.Kept) // macros and the like go back as they were
```

`ToEditable` returns an error for a document that would not survive the trip.
Some things that don't show are not checked, and saving drops them from every
block that was written as markdown, edited or not: every `localId`, a panel's own icon, a card's width and layout, a code
block's `uniqueId`, a link's Confluence metadata, empty paragraphs. A status
reads in capitals. The browser editor works on the document itself and keeps
them.
Also there: `FromText` and `LinkMentions` for comments that mention people,
`ToggleTask` for a checkbox, `Fingerprint` to notice a change made meanwhile,
`ReplaceMedia` for the pictures. See the
[package documentation](https://pkg.go.dev/github.com/cornedor/adf).

Emoji shortcodes come from [cornedor/emoji](https://github.com/cornedor/emoji).

### The markdown

GitHub's markdown, plus what ADF adds to it:

| ADF | Markdown |
| --- | --- |
| heading, list, task, quote, rule, code, table | as GitHub's |
| panel | `<!-- panel:info -->` … `<!-- /panel -->` |
| expand | `<!-- expand: Title -->` … `<!-- /expand -->` |
| status, date | `<status color="green">DONE</status>`, `<date>2026-01-31</date>` |
| text colour, highlight | `<span style="color:#bf2600">…</span>`, `background-color` |
| underline, sub, sup | `<u>`, `<sub>`, `<sup>` |
| cell colour | `<!-- bg:#ffebe6 -->` at the start of the cell |
| decision | `<> Text` |
| header cell off the first row | `<!-- th -->` at the start of the cell |
| smart link, card | `<https://…>`, `<!-- card: https://… -->` on its own line |
| mention, emoji | `@Name`, `:shortcode:` |
| picture (to read) | `![name](attachment#MEDIA-ID "320px wrap-left")`: see `ReplaceMedia` |
| columns (to read) | `<!-- layout -->`, then `<!-- column: 50 -->` … `<!-- /column -->` each, `<!-- /layout -->` |
| page tree of laneway's servers (to read) | `<!-- tree: open=2, toggle -->` … `<!-- /tree -->` |

And from `ToEditable`, naming what is in `Kept`:

| Kept | Markdown |
| --- | --- |
| a block markdown can't hold | `<!-- keep:1 … -->` |
| a block whose content can be edited | `<!-- block:1 … -->` … `<!-- /block -->` |
| a table's shape and colours | `<!-- table:1 … -->` above it |
| an inline node | `⟦1 @Name⟧` |

`ToMarkdown` is for reading: it does not escape text that happens to look like
markdown (`5 * 3 * 2`), which `ToEditable` does.

## Pictures and files

A document names a file by a Media Services id, which Jira's API gives for no
attachment. Package `media` finds the attachment and serves it safely:

```go
import "github.com/cornedor/adf/media"

var ids media.IDs // one for each Jira site; each attachment is asked once

// get does a signed-in GET on the site with a client from media.NoRedirect.
id, err := ids.Find(ctx, get, attachmentIDs, mediaID) // among one issue's attachments
// GET media.ContentPath(id), redirects followed, then:
err = media.Serve(w, resp.Body, filename, 16<<20) // pictures show, the rest downloads
```

`media.Refs(docs...)` lists the files documents show: none means nothing to
ask. In the browser, `mediaSrc(id)` gives the viewer the address of your route.

## Browser

Serve the files under one path:

```go
import "github.com/cornedor/adf/web"

mux.Handle("/adf/", http.StripPrefix("/adf/", http.FileServerFS(web.FS)))
```

```html
<link rel="stylesheet" href="/adf/css/theme.css">   <!-- only without a look of your own -->
<link rel="stylesheet" href="/adf/css/editor.css">  <!-- only with the editor or viewer; before content.css -->
<link rel="stylesheet" href="/adf/css/content.css">
```

```js
import { render } from '/adf/js/md.js';
el.append(render(markdown, { site: 'https://example.atlassian.net' })); // in an element with class md

import { rte } from '/adf/js/rte.js';
const editor = rte({ doc, upload, findPeople, onChange });
el.append(editor.toolbar, editor.el);
editor.getDoc(); // ADF

const viewer = rte({ doc, readOnly: true, mediaSrc: id => '/media/' + id }); // the document, to read
el.append(viewer.el);

editor.destroy(); viewer.destroy(); // when they leave the page
```

The options are listed at the top of [md.js](web/js/md.js) and
[rte.js](web/js/rte.js). `render` never parses its input as HTML. [html2md.js](web/js/html2md.js) turns
pasted HTML into the same markdown.

`ToMarkdown` writes an emoji as its shortcode, and `render` draws it once the
page has handed over the table, built from [cornedor/emoji](https://github.com/cornedor/emoji)'s
`emoji.Names` and `emoji.Glyph`:

```js
import { emojiTable } from '/adf/js/md.js';
emojiTable({ rocket: '🚀' });
```

What only your page knows goes through `configure`, once, before the first
render. Everything in it is optional:

```js
import { configure } from '/adf/js/host.js';

configure({
  T: (msg, ...args) => translate(msg, args),   // labels; the message is the English text
  issueCard: key => fetchCard(key),            // {Summary, Status, Done, InProgress, Assignee, AvatarURL}; asked per pill: cache it
  issueHref: key => '/issue/' + key,           // where onKey opens an issue
  avatar: (name, url, size) => element,
  highlight: (lang, code) => tokens(lang, code), // Promise of [[from, to, class], …]
});
```

`theme.css` lists every CSS variable and shared class the other two sheets
use, with defaults for light and dark. A page with its own look defines those
itself and leaves the sheet out.

A document is drawn in a box with class `md`, its pictures in `.rte-media`. A rule
of your own for `.md img`, a `max-height` for one, hits those too and stretches
them: leave them out with `:not(.rte-media img)`.

## Example

```sh
go run ./example   # http://127.0.0.1:8090
```

## Tests

`go test ./...` runs everything: the modules' own tests with node, and the
editor in a headless Chrome (the one in the `PATH`, or `CHROME=/path`). Without
either, that part is skipped.

## Licence

MIT, see [LICENSE](LICENSE). Third-party parts keep their own:

- `web/third_party/prosemirror`: ProseMirror and what it stands on, MIT
- `web/js/icons.js`: Lucide, ISC ([licence](web/third_party/lucide/LICENSE))
