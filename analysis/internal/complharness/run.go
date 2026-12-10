package complharness

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go-modernized-tour/analysis/lsplite"
)

// KeepTop is how many labels a Result keeps.
const KeepTop = 5

// Result is a server's answer to one case.
type Result struct {
	ID       string        `json:"id"`
	Expected string        `json:"expected"`
	Top      []string      `json:"top"`               // first KeepTop labels, in display order
	Rank     int           `json:"rank"`              // 0-based index of Expected in the full list, -1 if absent
	Insert   string        `json:"insert,omitempty"`  // call-snippet cases: what the expected item inserts
	Imports  string        `json:"imports,omitempty"` // unimported cases: what the expected item imports
	Count    int           `json:"count"`             // number of items returned
	Err      string        `json:"err,omitempty"`     // error response, timeout or panic
	Crash    bool          `json:"crash,omitempty"`   // the server panicked or died
	Duration time.Duration `json:"-"`
}

// Item is a completion item as the harness sees it.
type Item struct {
	Label  string             // trimmed (gopls labels "return " with a space)
	Insert string             // the text it inserts: textEdit, insertText or label
	Edits  []lsplite.TextEdit // additionalTextEdits (an import)
}

// Completer answers completion requests. Complete sends the edited text (as
// the editor does before asking) and then the completion request, and
// returns the items in display order.
type Completer interface {
	Complete(text string, pos lsplite.Position) ([]Item, error)
}

type crashError struct{ msg string }

func (e crashError) Error() string { return e.msg }

// Run sends every case to c, timing each request (text sync + completion).
func Run(c Completer, cases []Case) []Result {
	return RunSplit(c, c, cases)
}

// RunSplit sends the unimported kinds' cases to unimp and the others to c.
func RunSplit(c, unimp Completer, cases []Case) []Result {
	out := make([]Result, len(cases))
	for i, cs := range cases {
		c := c
		if cs.Kind.NeedsUnimported() {
			c = unimp
		}
		start := time.Now()
		items, err := c.Complete(cs.Text, cs.Pos)
		r := Result{ID: cs.ID(), Expected: cs.Expected, Duration: time.Since(start), Rank: -1, Count: len(items)}
		if err != nil {
			r.Err = err.Error()
			_, r.Crash = err.(crashError)
		}
		labels := make([]string, len(items))
		for i, it := range items {
			labels[i] = it.Label
		}
		r.Rank = slices.Index(labels, cs.Expected)
		if i := slices.Index(labels, cs.Also); cs.Also != "" && i >= 0 && (r.Rank < 0 || i < r.Rank) {
			r.Rank = i
		}
		if cs.Kind == KindCallSnippet && r.Rank >= 0 {
			// Only a hit if choosing the item opens the call.
			r.Insert = items[r.Rank].Insert
			if !strings.HasPrefix(r.Insert, cs.Expected+"(") {
				r.Rank = -1
			}
		}
		if cs.Import != "" && r.Rank >= 0 {
			// Only a hit if choosing the item imports the right package.
			added := importsAdded(cs.Text, items[r.Rank].Edits)
			r.Imports = strings.Join(added, ",")
			if !slices.Contains(added, cs.Import) {
				r.Rank = -1
			}
		}
		r.Top = labels[:min(KeepTop, len(labels))]
		out[i] = r
	}
	return out
}

// importsAdded applies edits to text and returns the import paths the result
// has that text hadn't.
func importsAdded(text string, edits []lsplite.TextEdit) []string {
	imports := func(src string) []string {
		f, _ := parser.ParseFile(token.NewFileSet(), "", src, parser.ImportsOnly)
		var out []string
		if f != nil {
			for _, is := range f.Imports {
				p, _ := strconv.Unquote(is.Path.Value)
				out = append(out, p)
			}
		}
		return out
	}
	before := imports(text)
	sorted := slices.Clone(edits)
	sort.SliceStable(sorted, func(i, j int) bool {
		return lsplite.OffsetOf(text, sorted[i].Range.Start) > lsplite.OffsetOf(text, sorted[j].Range.Start)
	})
	after := text
	for _, e := range sorted {
		after = after[:lsplite.OffsetOf(after, e.Range.Start)] + e.NewText + after[lsplite.OffsetOf(after, e.Range.End):]
	}
	var added []string
	for _, p := range imports(after) {
		if !slices.Contains(before, p) {
			added = append(added, p)
		}
	}
	return added
}

// Lsplite drives an lsplite.Server through Server.Handle with JSON-RPC
// strings, the same messages the editor's LSP client sends.
type Lsplite struct {
	s       *lsplite.Server
	uri     string
	version int
	id      int
}

// NewLsplite starts a server with the given type-data archive and
// auto-import index.
func NewLsplite(archive, index []byte) (*Lsplite, error) {
	l := &Lsplite{s: lsplite.New(func(string) {}), uri: "file:///tour/main.go"}
	if err := l.s.SetTypeData(archive); err != nil {
		return nil, err
	}
	if err := l.s.SetImportIndex(index); err != nil {
		return nil, err
	}
	if _, err := l.call("initialize", map[string]any{"capabilities": clientCapabilities}); err != nil {
		return nil, err
	}
	l.notify("initialized", map[string]any{})
	l.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": l.uri, "languageId": "go", "version": 0, "text": ""},
	})
	return l, nil
}

func (l *Lsplite) handle(msg string) (resp string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = crashError{fmt.Sprintf("panic: %v", p)}
		}
	}()
	return l.s.Handle(msg), nil
}

func (l *Lsplite) notify(method string, params any) error {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	_, err := l.handle(string(b))
	return err
}

func (l *Lsplite) call(method string, params any) (json.RawMessage, error) {
	l.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": l.id, "method": method, "params": params})
	resp, err := l.handle(string(b))
	if err != nil {
		return nil, err
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(resp), &r); err != nil {
		return nil, fmt.Errorf("bad response %q: %v", resp, err)
	}
	if r.Error != nil {
		return nil, fmt.Errorf("%s: %s", method, r.Error.Message)
	}
	return r.Result, nil
}

func (l *Lsplite) Complete(text string, pos lsplite.Position) ([]Item, error) {
	l.version++
	err := l.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": l.uri, "version": l.version},
		"contentChanges": []map[string]any{{"text": text}},
	})
	if err != nil {
		return nil, err
	}
	res, err := l.call("textDocument/completion", completionParams(l.uri, pos))
	if err != nil {
		return nil, err
	}
	return parseCompletion(res)
}

func completionParams(uri string, pos lsplite.Position) map[string]any {
	return map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     pos,
		"context":      map[string]any{"triggerKind": 1}, // invoked
	}
}

// clientCapabilities is what both servers are told about the client: like
// the editor's @codemirror/lsp-client, it supports snippets.
var clientCapabilities = map[string]any{
	"textDocument": map[string]any{
		"completion": map[string]any{"completionItem": map[string]any{"snippetSupport": true}},
	},
}

// parseCompletion reads a CompletionList, CompletionItem[] or null and
// returns the items in the order an editor shows them: by sortText (falling
// back to the label), stable.
func parseCompletion(raw json.RawMessage) ([]Item, error) {
	type item struct {
		Label      string `json:"label"`
		SortText   string `json:"sortText"`
		InsertText string `json:"insertText"`
		TextEdit   *struct {
			NewText string `json:"newText"`
		} `json:"textEdit"`
		AdditionalTextEdits []lsplite.TextEdit `json:"additionalTextEdits"`
	}
	var items []item
	if t := strings.TrimSpace(string(raw)); t == "" || t == "null" {
		return nil, nil
	} else if t[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
	} else {
		var list struct {
			Items []item `json:"items"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		items = list.Items
	}
	sort.SliceStable(items, func(i, j int) bool {
		ki, kj := items[i].SortText, items[j].SortText
		if ki == "" {
			ki = items[i].Label
		}
		if kj == "" {
			kj = items[j].Label
		}
		return ki < kj
	})
	out := make([]Item, len(items))
	for i, it := range items {
		ins := it.Label
		if it.TextEdit != nil {
			ins = it.TextEdit.NewText
		} else if it.InsertText != "" {
			ins = it.InsertText
		}
		out[i] = Item{Label: strings.TrimSpace(it.Label), Insert: ins, Edits: it.AdditionalTextEdits}
	}
	return out, nil
}

// Stats summarizes results.
type Stats struct {
	N, Top1, Top5, Errors, Crashes int
	P50, P95, Max                  time.Duration
}

func (s Stats) pct(n int) string {
	if s.N == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(n)/float64(s.N))
}

// Summarize computes Stats over results.
func Summarize(rs []Result) Stats {
	var s Stats
	var ds []time.Duration
	for _, r := range rs {
		s.N++
		if r.Rank == 0 {
			s.Top1++
		}
		if r.Rank >= 0 && r.Rank < 5 {
			s.Top5++
		}
		if r.Err != "" {
			s.Errors++
		}
		if r.Crash {
			s.Crashes++
		}
		ds = append(ds, r.Duration)
	}
	if len(ds) > 0 {
		slices.Sort(ds)
		s.P50, s.P95, s.Max = ds[len(ds)/2], ds[(len(ds)*95)/100], ds[len(ds)-1]
	}
	return s
}

// ByKind groups results by the kind recorded in their ID.
func ByKind(rs []Result) map[Kind][]Result {
	m := map[Kind][]Result{}
	for _, r := range rs {
		k := Kind(r.ID[strings.LastIndexByte(r.ID, ':')+1:])
		m[k] = append(m[k], r)
	}
	return m
}

// Report writes a table comparing servers, one column group per server, with
// a row per kind and an overall row. Durations are only shown when a
// server's results were timed in this run (timed[name]).
func Report(w io.Writer, names []string, results map[string][]Result, timed map[string]bool) {
	fmt.Fprintf(w, "%-18s %5s", "kind", "cases")
	for _, n := range names {
		fmt.Fprintf(w, " | %-8s top1    top5   err  p50     p95", n)
	}
	fmt.Fprintln(w)
	row := func(label string, per map[string][]Result) {
		n := 0
		for _, name := range names {
			n = max(n, len(per[name]))
		}
		fmt.Fprintf(w, "%-18s %5d", label, n)
		for _, name := range names {
			s := Summarize(per[name])
			p50, p95 := "-", "-"
			if timed[name] {
				p50, p95 = fmtDur(s.P50), fmtDur(s.P95)
			}
			errs := fmt.Sprint(s.Errors)
			if s.Crashes > 0 {
				errs = fmt.Sprintf("%d(%d!)", s.Errors, s.Crashes)
			}
			fmt.Fprintf(w, " | %-8s %6s  %6s  %4s  %-6s  %-6s", "", s.pct(s.Top1), s.pct(s.Top5), errs, p50, p95)
		}
		fmt.Fprintln(w)
	}
	for _, k := range Kinds {
		per := map[string][]Result{}
		for _, name := range names {
			per[name] = ByKind(results[name])[k]
		}
		row(string(k), per)
	}
	row("all", results)
}

func fmtDur(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	default:
		return fmt.Sprintf("%.1fms", float64(d.Microseconds())/1000)
	}
}
