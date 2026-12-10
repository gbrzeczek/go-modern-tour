package gencontent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/tools/present"
)

// Index is web/src/content/tour/index.json: the lesson tree, small enough
// to ship with the main bundle. Chapters' text and code load lazily.
type Index struct {
	Source   Source         `json:"source"`
	Parts    []Part         `json:"parts"`
	Chapters []ChapterEntry `json:"chapters"`
	Changes  []string       `json:"changes"` // our changes to the text, for the attribution page
}

// Source says where the content came from.
type Source struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	Dir     string `json:"dir"`
}

// Part is one of the Tour's modules ("Basics"), a group of chapters.
type Part struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"` // HTML
	Chapters    []string `json:"chapters"`
}

// ChapterEntry is a chapter (one .article file) as the lesson tree shows it.
type ChapterEntry struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Pages       []string `json:"pages"` // page titles
}

// Chapter is web/src/content/tour/chapters/<id>.json.
type Chapter struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Pages []Page `json:"pages"`
}

// Page is one lesson page (a section of the article).
type Page struct {
	Title string `json:"title"`
	HTML  string `json:"html"`
	File  string `json:"file,omitempty"` // the program, relative to the Tour root ("basics/packages.go")
	Code  string `json:"code,omitempty"`
	Check *Check `json:"check,omitempty"`
}

// Check is an exercise check: a second file run with the user's program
// (see web/src/content/checks).
type Check struct {
	Name string `json:"name"`
	Src  string `json:"src"`
}

// checkSolutions names the Tour solution (solutions/<file>) each check is
// tested against.
var checkSolutions = map[string]string{
	"slices":    "slices.go",
	"maps":      "maps.go",
	"reader":    "readers.go",
	"images":    "image.go",
	"trees":     "binarytrees.go",
	"stringers": "stringers.go",
	"rot13":     "rot13.go",
	"loops":     "loops.go",
	"errors":    "errors.go",
	"fibonacci": "fib.go",
	"crawler":   "webcrawler.go",
}

// Output paths, relative to the repository root. Convert owns the
// directories in OwnedDirs: they hold nothing but its output.
const (
	ContentDir  = "web/src/content/tour"
	CodeDir     = "web/src/content/code"
	ImageDir    = "web/public/tour"
	SolutionDir = "analysis/internal/gencontent/testdata/solutions"
	ChecksDir   = "web/src/content/checks" // hand-written input
)

// OwnedDirs are emptied and rewritten by Convert's caller.
var OwnedDirs = []string{ContentDir, CodeDir, ImageDir, SolutionDir}

// Convert converts the Tour at tour (the _content/tour directory) and
// returns the files to write, keyed by path relative to the repository
// root. license is x/website's LICENSE file; checks holds the check
// sources by name. The output depends only on its inputs.
func Convert(tour fs.FS, license []byte, checkSrc map[string][]byte) (map[string][]byte, error) {
	out := map[string][]byte{}
	idx := Index{
		Source:  Source{Module: Module, Version: Version, Dir: TourDir},
		Changes: []string{},
	}
	for _, o := range overrides {
		idx.Changes = append(idx.Changes, o.Why)
	}

	values, err := fs.ReadFile(tour, "static/js/values.js")
	if err != nil {
		return nil, err
	}
	parts, err := parseTOC(string(values))
	if err != nil {
		return nil, err
	}

	// Pages by "chapter/n", to validate internal links.
	pageExists := map[string]bool{}
	var chapters []*Chapter
	usedChecks := map[string]bool{}
	images := map[string]bool{}
	for pi := range parts {
		p := &parts[pi]
		if t, ok := partTitles[p.ID]; ok {
			p.Title = t
		}
		if p.Description, err = rewriteLinks(p.Description); err != nil {
			return nil, fmt.Errorf("part %s: %v", p.ID, err)
		}
		for _, id := range p.Chapters {
			ch, entry, err := convertChapter(tour, id, checkSrc, images)
			if err != nil {
				return nil, err
			}
			for i, pg := range ch.Pages {
				pageExists[fmt.Sprintf("%s/%d", id, i+1)] = true
				if pg.File != "" {
					out[CodeDir+"/"+pg.File] = []byte(pg.Code)
				}
				if pg.Check != nil {
					usedChecks[pg.Check.Name] = true
				}
			}
			chapters = append(chapters, ch)
			idx.Chapters = append(idx.Chapters, entry)
		}
	}
	idx.Parts = parts

	for name := range checkSrc {
		if !usedChecks[name] {
			return nil, fmt.Errorf("check %s.go is not used by any page", name)
		}
		sol, err := fs.ReadFile(tour, "solutions/"+checkSolutions[name])
		if err != nil {
			return nil, fmt.Errorf("check %s: solution: %v", name, err)
		}
		out[SolutionDir+"/"+name+".go"] = sol
	}

	// Internal links ("#/chapter/n") must name a page.
	for _, ch := range chapters {
		for i, pg := range ch.Pages {
			for _, m := range internalHref.FindAllStringSubmatch(pg.HTML, -1) {
				if !pageExists[m[1]] {
					return nil, fmt.Errorf("%s page %d: link to missing page %s", ch.ID, i+1, m[1])
				}
			}
		}
	}

	for name := range images {
		b, err := fs.ReadFile(tour, "static/img/"+name)
		if err != nil {
			return nil, err
		}
		out[ImageDir+"/"+name] = b
	}

	for _, ch := range chapters {
		b, err := marshal(ch)
		if err != nil {
			return nil, err
		}
		out[ContentDir+"/chapters/"+ch.ID+".json"] = b
	}
	b, err := marshal(idx)
	if err != nil {
		return nil, err
	}
	out[ContentDir+"/index.json"] = b
	out[ContentDir+"/LICENSE"] = license
	return out, nil
}

var internalHref = regexp.MustCompile(`href="#/([a-z]+/[0-9]+)"`)

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "\t")
	err := enc.Encode(v)
	return buf.Bytes(), err
}

func convertChapter(tour fs.FS, id string, checkSrc map[string][]byte, images map[string]bool) (*Chapter, ChapterEntry, error) {
	name := id + ".article"
	src, err := fs.ReadFile(tour, name)
	if err != nil {
		return nil, ChapterEntry{}, err
	}
	text := string(src)
	for _, o := range overrides {
		if o.File != name {
			continue
		}
		if n := strings.Count(text, o.Old); n != 1 {
			return nil, ChapterEntry{}, fmt.Errorf("%s: override (%s) matches %d times, want 1", name, o.Why, n)
		}
		text = strings.Replace(text, o.Old, o.New, 1)
	}
	present.PlayEnabled = true
	ctx := &present.Context{ReadFile: func(f string) ([]byte, error) { return fs.ReadFile(tour, path.Clean(f)) }}
	doc, err := ctx.Parse(strings.NewReader(playgroundPrep(text)), name, 0)
	if err != nil {
		return nil, ChapterEntry{}, err
	}
	ch := &Chapter{ID: id, Title: doc.Title}
	entry := ChapterEntry{ID: id, Title: doc.Title, Description: doc.Subtitle, Pages: []string{}}
	for _, sec := range doc.Sections {
		pg := Page{Title: sec.Title}
		var html strings.Builder
		for _, e := range sec.Elem {
			switch e := e.(type) {
			case present.Code:
				if !e.Play {
					fmt.Fprintf(&html, "<pre><code>%s</code></pre>\n", escape(string(e.Raw)))
					continue
				}
				if pg.File != "" {
					return nil, entry, fmt.Errorf("%s: %q plays two programs", name, sec.Title)
				}
				pg.File = playPath(e.Cmd)
				pg.Code = string(e.Raw)
				if s, ok := checkSrc[checks[pg.File]]; ok {
					pg.Check = &Check{Name: checks[pg.File], Src: string(s)}
				}
			case present.Image:
				file := path.Base(e.URL)
				if e.URL != "/tour/static/img/"+file {
					return nil, entry, fmt.Errorf("%s: image outside static/img: %s", name, e.URL)
				}
				alt, ok := imageAlt[file]
				if !ok {
					return nil, entry, fmt.Errorf("%s: image %s has no text alternative (imageAlt)", name, file)
				}
				images[file] = true
				fmt.Fprintf(&html, `<img src="tour/%s" alt="%s"`, file, escape(alt))
				if e.Width > 0 {
					fmt.Fprintf(&html, ` width="%d"`, e.Width)
				}
				if e.Height > 0 {
					fmt.Fprintf(&html, ` height="%d"`, e.Height)
				}
				html.WriteString(">\n")
			default:
				if err := renderElem(&html, e); err != nil {
					return nil, entry, fmt.Errorf("%s: %q: %v", name, sec.Title, err)
				}
			}
		}
		// A blank line between bullets splits a present list in two.
		body := strings.ReplaceAll(html.String(), "</ul>\n<ul>\n", "")
		if pg.HTML, err = rewriteLinks(body); err != nil {
			return nil, entry, fmt.Errorf("%s: %q: %v", name, sec.Title, err)
		}
		// present leaves links it can't parse as text.
		if strings.Contains(pg.HTML, "[[") || strings.Contains(pg.HTML, "javascript:") {
			return nil, entry, fmt.Errorf("%s: %q: unconverted link in %s", name, sec.Title, pg.HTML)
		}
		ch.Pages = append(ch.Pages, pg)
		entry.Pages = append(entry.Pages, pg.Title)
	}
	if len(ch.Pages) == 0 {
		return nil, entry, fmt.Errorf("%s: no pages", name)
	}
	return ch, entry, nil
}

// playPath returns the file of a ".play [flags] file" command.
func playPath(cmd string) string {
	f := strings.Fields(cmd)
	return f[len(f)-1]
}

// playgroundPrep prepares a source for a Tour that runs programs on the Go
// Playground, as the hosted Tour does (x/website internal/tour,
// gaePrepContent): the prefix "#appengine:" and one space after it are
// removed, and the first non-blank line after a run of such lines (its
// local-install alternative) is dropped.
func playgroundPrep(s string) string {
	const prefix = "#appengine:"
	var b strings.Builder
	sc := bufio.NewScanner(strings.NewReader(s))
	drop := false
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			line = strings.TrimPrefix(rest, " ")
			drop = true
		} else if drop {
			drop = false
			if line != "" {
				continue
			}
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// parseTOC reads the Tour's table of contents from static/js/values.js
// (an AngularJS value holding a JavaScript array literal).
func parseTOC(js string) ([]Part, error) {
	start := strings.Index(js, "value('tableOfContents', [")
	end := strings.Index(js, "}]).")
	if start < 0 || end < start {
		return nil, fmt.Errorf("values.js: tableOfContents not found")
	}
	var parts []Part
	for _, obj := range strings.Split(js[start:end], "}, {") {
		var p Part
		for _, m := range tocString.FindAllStringSubmatch(obj, -1) {
			v, err := strconv.Unquote(`"` + strings.ReplaceAll(strings.ReplaceAll(m[2], `\'`, `'`), `"`, `\"`) + `"`)
			if err != nil {
				return nil, fmt.Errorf("values.js: %s: %v", m[1], err)
			}
			switch m[1] {
			case "id":
				p.ID = v
			case "title":
				p.Title = v
			case "description":
				p.Description = v
			}
		}
		if m := tocLessons.FindStringSubmatch(obj); m != nil {
			for _, l := range strings.Split(m[1], ",") {
				p.Chapters = append(p.Chapters, strings.Trim(strings.TrimSpace(l), "'"))
			}
		}
		if p.ID == "" || p.Title == "" || len(p.Chapters) == 0 {
			return nil, fmt.Errorf("values.js: incomplete module %q", obj)
		}
		parts = append(parts, p)
	}
	ids := map[string]bool{}
	for _, p := range parts {
		for _, c := range p.Chapters {
			if ids[c] {
				return nil, fmt.Errorf("values.js: chapter %s listed twice", c)
			}
			ids[c] = true
		}
	}
	return parts, nil
}

var (
	tocString  = regexp.MustCompile(`'(id|title|description)':\s*'((?:[^'\\]|\\.)*)'`)
	tocLessons = regexp.MustCompile(`'lessons':\s*\[([^\]]*)\]`)
)
