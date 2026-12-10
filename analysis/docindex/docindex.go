// Package docindex holds the documentation shown on hover and with
// signature help, one file per package: web/src/lsp/docs/<name>.json,
// generated at build time (internal/gendata) and fetched by the worker the
// first time a request needs that package (see Server.DocsNeeded).
//
// Docs are keyed by golang.org/x/tools/go/types/objectpath, which names an
// object relative to its package ("Println", "Builder.M4" for a method,
// "Request.UF2" for a field) the same way whether the package was
// type-checked from source (at build time) or decoded from the type data
// (in the browser). The key "" is the package's own doc. The builtin
// package's docs are keyed by plain name ("len", "error").
//
// Docs are Markdown, rendered from Go doc comments with go/doc/comment, so
// doc links ([strings.Builder]) become pkg.go.dev links.
package docindex

import (
	"encoding/json"
	"fmt"
	"go/doc/comment"
	"strings"
)

// Version changes when the format does.
const Version = 1

// Builtin is the path the builtin package's docs are stored under.
const Builtin = "builtin"

type Package struct {
	Version int               `json:"version"`
	Path    string            `json:"path"`
	Docs    map[string]string `json:"docs"` // objectpath (or builtin name) -> Markdown
}

// FileName is the doc file of the package with import path path.
func FileName(path string) string {
	return strings.ReplaceAll(path, "/", "_") + ".json"
}

func Read(data []byte) (*Package, error) {
	var p Package
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("docindex: %v", err)
	}
	if p.Version != Version {
		return nil, fmt.Errorf("docindex: unsupported version %d", p.Version)
	}
	return &p, nil
}

func Write(p *Package) ([]byte, error) {
	p.Version = Version
	return json.Marshal(p)
}

// BaseURL is where doc links and "on pkg.go.dev" links point.
const BaseURL = "https://pkg.go.dev"

// Markdown renders a doc comment's text (CommentGroup.Text) of the package
// self as Markdown. parser resolves doc links, which point to pkg.go.dev;
// links into the user's package (self "" or "main") render as plain text.
func Markdown(text string, parser *comment.Parser, self string) string {
	pr := &comment.Printer{
		HeadingLevel: 4,
		DocLinkURL: func(link *comment.DocLink) string {
			l := *link
			if l.ImportPath == "" {
				l.ImportPath = self // a link within the package
			}
			if l.ImportPath == "" || l.ImportPath == "main" {
				return ""
			}
			return l.DefaultURL(BaseURL)
		},
	}
	return strings.TrimSpace(string(pr.Markdown(parser.Parse(text))))
}
