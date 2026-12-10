package gencontent

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// miniTour is a small Tour in the real format: values.js and the article
// below are excerpts of x/website's _content/tour (BSD-3-Clause, © The Go
// Authors), lightly cut.
func miniTour(article string) fstest.MapFS {
	return fstest.MapFS{
		"static/js/values.js": {Data: []byte(`'use strict';

angular.module('tour.values', []).

// List of modules with description and lessons in it.
value('tableOfContents', [{
    'id': 'concurrency',
    'title': 'Concurrency',
    'description': '<p>Go provides concurrency features as part of the <a href="/ref/spec">core</a> language.</p>',
    'lessons': ['concurrency']
}]).

value('translation', {
    'off': 'off',
}).
`)},
		"concurrency.article":                             {Data: []byte(article)},
		"concurrency/goroutines.go":                       {Data: []byte("//go:build OMIT\n\npackage main\n\nfunc main() {}\n")},
		"concurrency/channels.go":                         {Data: []byte("package main\n\nfunc main() { _ = make(chan int) }\n")},
		"static/img/tree.png":                             {Data: []byte("PNG")},
		"solutions/binarytrees.go":                        {Data: []byte("package main\n")},
		"concurrency/exercise-equivalent-binary-trees.go": {Data: []byte("package main\n\nfunc main() {}\n")},
	}
}

const miniArticle = `Concurrency
Go provides concurrency constructions as part of the core language. This lesson presents them and gives some examples on how they can be used.

The Go Authors
https://golang.org

* Goroutines

A _goroutine_ is a lightweight thread managed by the Go runtime.

	go f(x, y, z)

starts a new goroutine running

	f(x, y, z)

See [[/ref/spec#Go_statements][the spec]], the [[/tour/concurrency/2][next page]] or [[https://en.wikipedia.org/wiki/Thread_(computing)][threads]].

.play concurrency/goroutines.go

* Channels

- one
- two

- three

#appengine: Runs on the playground.
Runs locally.

Continue on the [[javascript:click('.next-page')][next page]] or the [[/tour/list][list]].

.play concurrency/channels.go

* Exercise: Equivalent Binary Trees

.image /tour/static/img/tree.png

.play concurrency/exercise-equivalent-binary-trees.go
`

func convertMini(t *testing.T, article string, checks map[string][]byte) map[string][]byte {
	t.Helper()
	out, err := Convert(miniTour(article), []byte("LICENSE"), checks)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func chapterOf(t *testing.T, out map[string][]byte, id string) Chapter {
	t.Helper()
	var ch Chapter
	if err := json.Unmarshal(out[ContentDir+"/chapters/"+id+".json"], &ch); err != nil {
		t.Fatal(err)
	}
	return ch
}

func TestConvert(t *testing.T) {
	out := convertMini(t, miniArticle, nil)
	ch := chapterOf(t, out, "concurrency")
	if ch.Title != "Concurrency" || len(ch.Pages) != 3 {
		t.Fatalf("chapter: %+v", ch)
	}
	p := ch.Pages[0]
	for _, want := range []string{
		"<p>A <i>goroutine</i> is a lightweight thread managed by the Go runtime.</p>",
		"<pre><code>go f(x, y, z)</code></pre>",
		`<a href="https://go.dev/ref/spec#Go_statements" target="_blank" rel="noopener">the spec</a>`,
		`<a href="#/concurrency/2">next page</a>`,
		`<a href="https://en.wikipedia.org/wiki/Thread_(computing)" target="_blank" rel="noopener">threads</a>`,
	} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("page 1 lacks %s:\n%s", want, p.HTML)
		}
	}
	// The program loses present's OMIT lines, as on the hosted Tour.
	if p.File != "concurrency/goroutines.go" || p.Code != "package main\n\nfunc main() {}\n" {
		t.Errorf("page 1 program: %q %q", p.File, p.Code)
	}
	if got := string(out[CodeDir+"/concurrency/goroutines.go"]); got != p.Code {
		t.Errorf("program file %q differs from the page's code", got)
	}

	p = ch.Pages[1]
	for _, want := range []string{
		"<ul>\n<li>one</li>\n<li>two</li>\n<li>three</li>\n</ul>", // lists split by a blank line are merged
		"<p>Runs on the playground.</p>",                          // #appengine: kept, the local variant dropped
		`<a href="#" data-action="next">next page</a>`,
		`<a href="#" data-action="toc">list</a>`,
	} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("page 2 lacks %s:\n%s", want, p.HTML)
		}
	}
	if strings.Contains(p.HTML, "Runs locally") {
		t.Errorf("page 2 keeps the local-only line:\n%s", p.HTML)
	}

	p = ch.Pages[2]
	if !strings.Contains(p.HTML, `<img src="tour/tree.png" alt="Two binary trees`) {
		t.Errorf("page 3 image: %s", p.HTML)
	}
	if string(out[ImageDir+"/tree.png"]) != "PNG" {
		t.Error("image not copied")
	}
	if p.Check != nil || out[SolutionDir+"/trees.go"] != nil {
		t.Error("check attached without a check source")
	}

	var idx Index
	if err := json.Unmarshal(out[ContentDir+"/index.json"], &idx); err != nil {
		t.Fatal(err)
	}
	if len(idx.Parts) != 1 || idx.Parts[0].Chapters[0] != "concurrency" ||
		!strings.Contains(idx.Parts[0].Description, `href="https://go.dev/ref/spec" target="_blank"`) {
		t.Errorf("parts: %+v", idx.Parts)
	}
	if len(idx.Chapters) != 1 || strings.Join(idx.Chapters[0].Pages, "|") != "Goroutines|Channels|Exercise: Equivalent Binary Trees" ||
		!strings.HasPrefix(idx.Chapters[0].Description, "Go provides concurrency constructions") {
		t.Errorf("chapters: %+v", idx.Chapters)
	}
	if idx.Source.Version != Version || len(idx.Changes) != len(overrides) {
		t.Errorf("source/changes: %+v %v", idx.Source, idx.Changes)
	}
	if string(out[ContentDir+"/LICENSE"]) != "LICENSE" {
		t.Error("license not copied")
	}
}

func TestConvertCheck(t *testing.T) {
	out := convertMini(t, miniArticle, map[string][]byte{"trees": []byte("package main // check\n")})
	ch := chapterOf(t, out, "concurrency")
	if c := ch.Pages[2].Check; c == nil || c.Name != "trees" || c.Src != "package main // check\n" {
		t.Errorf("check: %+v", c)
	}
	if string(out[SolutionDir+"/trees.go"]) != "package main\n" {
		t.Error("solution not copied for the check's tests")
	}
	if _, err := Convert(miniTour(miniArticle), nil, map[string][]byte{"nosuch": nil}); err == nil {
		t.Error("an unused check source was accepted")
	}
}

func TestConvertDeterministic(t *testing.T) {
	a := convertMini(t, miniArticle, nil)
	b := convertMini(t, miniArticle, nil)
	if len(a) != len(b) {
		t.Fatal("different file sets")
	}
	for k := range a {
		if !bytes.Equal(a[k], b[k]) {
			t.Errorf("%s differs between runs", k)
		}
	}
}

func TestConvertErrors(t *testing.T) {
	for name, article := range map[string]string{
		"javascript link": strings.Replace(miniArticle, "[[/tour/list][list]]", "[[javascript:alert(1)][list]]", 1),
		"unparsed link":   strings.Replace(miniArticle, "[[/tour/list][list]]", `[[javascript:highlight(".x")][list]]`, 1),
		"missing page":    strings.Replace(miniArticle, "/tour/concurrency/2", "/tour/concurrency/9", 1),
		"two programs":    strings.Replace(miniArticle, ".play concurrency/channels.go", ".play concurrency/channels.go\n.play concurrency/goroutines.go", 1),
		"html element":    strings.Replace(miniArticle, "- one", ".html x.html\n\n- one", 1),
		"image elsewhere": strings.Replace(miniArticle, "/tour/static/img/tree.png", "/tour/static/tree.png", 1),
	} {
		if _, err := Convert(miniTour(article), nil, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestOverrideMustMatchOnce(t *testing.T) {
	fs := miniTour(miniArticle)
	// values.js names a welcome chapter whose text lacks the overridden
	// passages: the conversion must fail, not keep stale text.
	fs["static/js/values.js"].Data = bytes.Replace(fs["static/js/values.js"].Data, []byte("['concurrency']"), []byte("['welcome', 'concurrency']"), 1)
	fs["welcome.article"] = &fstest.MapFile{Data: []byte("Welcome!\n\n* Hello\n\nHi.\n")}
	if _, err := Convert(fs, nil, nil); err == nil || !strings.Contains(err.Error(), "matches 0 times") {
		t.Errorf("got %v", err)
	}
}

func TestPlaygroundPrep(t *testing.T) {
	in := "a\n#appengine: remote\n#appengine:\nlocal\nb\n#appengine: x\n\nc\n"
	want := "a\nremote\n\nb\nx\n\nc\n"
	if got := playgroundPrep(in); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestCommittedContent checks the committed output (`make content`) for
// consistency; TestRealTour compares it with a fresh conversion.
func TestCommittedContent(t *testing.T) {
	root := "../../.."
	var idx Index
	b, err := os.ReadFile(filepath.Join(root, ContentDir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &idx); err != nil {
		t.Fatal(err)
	}
	if idx.Source.Version != Version {
		t.Fatalf("content was generated from %s, pinned is %s: run make content", idx.Source.Version, Version)
	}
	programs := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(root, CodeDir, "*", "*.go"))
	for _, f := range files {
		rel, _ := filepath.Rel(filepath.Join(root, CodeDir), f)
		programs[filepath.ToSlash(rel)] = true
	}
	pages, checked := 0, 0
	for _, e := range idx.Chapters {
		var ch Chapter
		b, err := os.ReadFile(filepath.Join(root, ContentDir, "chapters", e.ID+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &ch); err != nil {
			t.Fatal(err)
		}
		if len(ch.Pages) != len(e.Pages) {
			t.Errorf("%s: index has %d pages, chapter %d", e.ID, len(e.Pages), len(ch.Pages))
		}
		for _, p := range ch.Pages {
			pages++
			if strings.Contains(p.HTML, "javascript:") || strings.Contains(p.HTML, "[[") {
				t.Errorf("%s %q: unconverted link", e.ID, p.Title)
			}
			for _, m := range imgSrc.FindAllStringSubmatch(p.HTML, -1) {
				if _, err := os.Stat(filepath.Join(root, ImageDir, strings.TrimPrefix(m[1], "tour/"))); err != nil {
					t.Errorf("%s %q: image %s: %v", e.ID, p.Title, m[1], err)
				}
			}
			if p.Check != nil {
				src, err := os.ReadFile(filepath.Join(root, ChecksDir, p.Check.Name+".go"))
				if err != nil || string(src) != p.Check.Src {
					t.Errorf("%s %q: check %s differs from %s (run make content): %v", e.ID, p.Title, p.Check.Name, ChecksDir, err)
				}
				checked++
			}
			if p.File == "" {
				continue
			}
			src, err := os.ReadFile(filepath.Join(root, CodeDir, p.File))
			if err != nil || string(src) != p.Code {
				t.Errorf("%s: %s differs from the chapter's code (%v)", e.ID, p.File, err)
			}
			delete(programs, p.File)
		}
	}
	for p := range programs {
		t.Errorf("program %s belongs to no page", p)
	}
	if checked != len(checks) {
		t.Errorf("%d pages have a check, want %d", checked, len(checks))
	}
	if pages < 90 {
		t.Errorf("only %d pages", pages)
	}
}

var imgSrc = regexp.MustCompile(`<img src="([^"]+)"`)

// TestRealTour converts the real Tour and compares the result with the
// committed content. Opt-in (CI runs `make content-check` instead):
//
//	TOUR_DIR=$(go env GOMODCACHE)/golang.org/x/website@<version>/_content/tour go test ./internal/gencontent
func TestRealTour(t *testing.T) {
	dir := os.Getenv("TOUR_DIR")
	if dir == "" {
		t.Skip("TOUR_DIR not set")
	}
	lic, err := os.ReadFile(filepath.Join(dir, "..", "..", "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][]byte{}
	files, _ := filepath.Glob(filepath.Join("../../..", ChecksDir, "*.go"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		checks[strings.TrimSuffix(filepath.Base(f), ".go")] = b
	}
	out, err := Convert(os.DirFS(dir), lic, checks)
	if err != nil {
		t.Fatal(err)
	}
	for p, b := range out {
		old, err := os.ReadFile(filepath.Join("../../..", p))
		if err != nil || !bytes.Equal(old, b) {
			t.Errorf("%s differs from the committed content: run make content", p)
		}
	}
}
