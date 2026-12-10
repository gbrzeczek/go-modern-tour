package gencontent

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/tools/present"
)

func escape(s string) string { return html.EscapeString(s) }

// renderElem writes a text element as HTML. Inline markup (`code`,
// *bold*, _italic_, [[url][links]]) is present's own (present.Style).
func renderElem(w *strings.Builder, e present.Elem) error {
	switch e := e.(type) {
	case present.Text:
		if e.Pre {
			// Raw keeps the indentation present strips from Lines.
			raw := e.Raw
			if raw == "" {
				raw = strings.Join(e.Lines, "\n")
			}
			fmt.Fprintf(w, "<pre><code>%s</code></pre>\n", escape(dedent(raw)))
			return nil
		}
		w.WriteString("<p>")
		for i, l := range e.Lines {
			if i > 0 {
				w.WriteByte('\n')
			}
			w.WriteString(string(present.Style(l)))
		}
		w.WriteString("</p>\n")
	case present.List:
		w.WriteString("<ul>\n")
		for _, b := range e.Bullet {
			fmt.Fprintf(w, "<li>%s</li>\n", present.Style(b))
		}
		w.WriteString("</ul>\n")
	case present.Link:
		fmt.Fprintf(w, "<p>%s</p>\n", present.Style("[["+e.URL.String()+"]["+e.Label+"]]"))
	default:
		// Fail on anything new upstream (.html, .iframe, .caption, ...),
		// so it gets a deliberate rendering.
		return fmt.Errorf("unsupported element %T (%s)", e, e.TemplateName())
	}
	return nil
}

// dedent removes the indentation common to all non-blank lines and the
// trailing newline.
func dedent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	prefix := ""
	first := true
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ind := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if first {
			prefix, first = ind, false
			continue
		}
		for !strings.HasPrefix(ind, prefix) {
			prefix = prefix[:len(prefix)-1]
		}
	}
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, prefix)
	}
	return strings.Join(lines, "\n")
}

var anchor = regexp.MustCompile(`<a href="([^"]*)"(?: target="[^"]*")?>`)

// rewriteLinks points links at this site or the web:
//
//   - "tour:next", "tour:toc" and the Tour's own javascript: actions for
//     the next page and "/tour/list" become in-app actions (data-action);
//   - "/tour/<chapter>/<n>" becomes the in-app route "#/<chapter>/<n>";
//   - other site-relative links ("/doc/...") point to go.dev;
//   - absolute links open in a new tab.
//
// Any other javascript: link is an error: it would need an override.
func rewriteLinks(s string) (string, error) {
	var err error
	out := anchor.ReplaceAllStringFunc(s, func(a string) string {
		href := html.UnescapeString(anchor.FindStringSubmatch(a)[1])
		switch {
		case href == "tour:next" || href == "javascript:click('.next-page')":
			return `<a href="#" data-action="next">`
		case href == "tour:toc" || href == "/tour/list":
			return `<a href="#" data-action="toc">`
		case strings.HasPrefix(href, "/tour/"):
			return fmt.Sprintf(`<a href="#/%s">`, escape(strings.TrimPrefix(href, "/tour/")))
		case strings.HasPrefix(href, "/"):
			href = "https://go.dev" + href
		}
		u, perr := url.Parse(href)
		if perr != nil || (u.Scheme != "https" && u.Scheme != "http") {
			if err == nil {
				err = fmt.Errorf("unsupported link %q", href)
			}
			return a
		}
		return fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener">`, escape(href))
	})
	return out, err
}
