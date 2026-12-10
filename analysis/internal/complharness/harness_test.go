package complharness

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"go-modernized-tour/analysis/internal/gendata"
	"go-modernized-tour/analysis/lsplite"
)

var (
	archiveOnce sync.Once
	archive     []byte
	archiveErr  error
)

func testArchive(t *testing.T) []byte {
	t.Helper()
	archiveOnce.Do(func() { archive, archiveErr = gendata.Generate(".", gendata.Packages) })
	if archiveErr != nil {
		t.Fatalf("generating type data: %v", archiveErr)
	}
	return archive
}

func testImporter(t *testing.T) *lsplite.Importer {
	imp, err := lsplite.NewImporter(testArchive(t))
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

const sample = `package main

import "fmt"

type T struct{ Name string }

func main() {
	t := T{Name: "héllo"}
	fmt.Println(t.Name, len(t.Name))
}

func get(t T) string {
	if t.Name == "" {
		return t.Name
	}
	return ""
}
`

func TestGenerate(t *testing.T) {
	cases := Generate("s.go", sample, testImporter(t))
	byID := map[string]Case{}
	for _, c := range cases {
		byID[c.ID()] = c
	}
	want := []struct {
		id, expected, line string // line: the cursor's line in the edited text, cursor as |
	}{
		{"s.go:9:9:selector-pkg", "Println", "\tfmt.Pri|(t.Name, len(t.Name))"},
		{"s.go:9:6:linetail-selector", "Println", "\tfmt.|"},
		{"s.go:9:14:call-arg", "t", "\tfmt.Println(|, len(t.Name))"},
		{"s.go:9:18:selector-field", "Name", "\tfmt.Println(t.Na|, len(t.Name))"},
		{"s.go:9:23:ident", "len", "\tfmt.Println(t.Name, l|(t.Name))"},
		{"s.go:9:23:linetail-ident", "len", "\tfmt.Println(t.Name, l|"},
		{"s.go:8:7:ident", "T", "\tt := |{Name: \"héllo\"}"},
		{"s.go:8:11:selector-field", "", ""}, // composite literal key is a plain ident
		{"s.go:8:11:ident", "Name", "\tt := T{Na|: \"héllo\"}"},
		{"s.go:13:3:keyword", "if", "\ti|"},
		{"s.go:14:6:keyword", "return", "\t\tret|"},
		{"s.go:9:16:deep", "t.Name", "\tfmt.Println(Na|, len(t.Name))"},
		{"s.go:9:9:call-snippet", "Println", "\tfmt.Pri|"},
		{"s.go:9:23:call-snippet", "len", "\tfmt.Println(t.Name, l|"},
	}
	for _, w := range want {
		c, ok := byID[w.id]
		if w.expected == "" {
			if ok {
				t.Errorf("unexpected case %s", w.id)
			}
			continue
		}
		if !ok {
			t.Errorf("missing case %s", w.id)
			continue
		}
		if c.Expected != w.expected {
			t.Errorf("%s: expected %q, want %q", w.id, c.Expected, w.expected)
		}
		start := strings.LastIndexByte(c.Text[:c.Offset], '\n') + 1
		end := len(c.Text)
		if i := strings.IndexByte(c.Text[c.Offset:], '\n'); i >= 0 {
			end = c.Offset + i
		}
		if got := c.Text[start:c.Offset] + "|" + c.Text[c.Offset:end]; got != w.line {
			t.Errorf("%s: line %q, want %q", w.id, got, w.line)
		}
		if lsplite.OffsetOf(c.Text, c.Pos) != c.Offset {
			t.Errorf("%s: position %v does not map back to offset %d", w.id, c.Pos, c.Offset)
		}
	}
	for _, c := range cases {
		if c.Expected == "t" && strings.Contains(c.ID(), ":8:2:") {
			t.Errorf("declaration became a case: %s", c.ID())
		}
	}
	// UTF-16 columns: the é before the cursor counts as one unit.
	src := "package main\n\nfunc main() {\n\ts := \"é\"; _ = s\n}\n"
	for _, c := range Generate("u.go", src, testImporter(t)) {
		if c.Kind == KindIdent && c.Expected == "s" && c.Pos.Character != 15 {
			t.Errorf("ident after é at UTF-16 column %d, want 15", c.Pos.Character)
		}
	}
}

func TestParseCompletion(t *testing.T) {
	for raw, want := range map[string][]Item{
		`null`:                          nil,
		`[{"label":"b"},{"label":"a"}]`: {{"a", "a"}, {"b", "b"}},
		`{"isIncomplete":false,"items":[{"label":"x","sortText":"2"},{"label":"y","sortText":"1"}]}`: {{"y", "y"}, {"x", "x"}},
		`{"items":[]}`: {},
		`[{"label":"return ","insertText":"return "},{"label":"f","textEdit":{"newText":"f($1)"},"insertText":"f"}]`: {{"f", "f($1)"}, {"return", "return "}},
	} {
		got, err := parseCompletion(json.RawMessage(raw))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("parseCompletion(%s) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

type fakeCompleter func(string, lsplite.Position) ([]Item, error)

func (f fakeCompleter) Complete(text string, pos lsplite.Position) ([]Item, error) {
	return f(text, pos)
}

func TestRunScoring(t *testing.T) {
	cases := []Case{
		{File: "f", Kind: KindIdent, Expected: "a"},
		{File: "f", Kind: KindIdent, Offset: 1, Pos: lsplite.Position{Character: 1}, Expected: "c"},
		{File: "f", Kind: KindCallArg, Offset: 2, Pos: lsplite.Position{Character: 2}, Expected: "z"},
		{File: "f", Kind: KindCallArg, Offset: 3, Pos: lsplite.Position{Character: 3}, Expected: "z"},
		{File: "f", Kind: KindCallSnippet, Offset: 4, Pos: lsplite.Position{Character: 4}, Expected: "a"},
		{File: "f", Kind: KindCallSnippet, Offset: 5, Pos: lsplite.Position{Character: 5}, Expected: "b"},
	}
	n := 0
	rs := Run(fakeCompleter(func(string, lsplite.Position) ([]Item, error) {
		n++
		switch n {
		case 3:
			return nil, errors.New("boom")
		case 4:
			return nil, crashError{"panic"}
		}
		return []Item{{"a", "a(${1:})"}, {"b", "b"}, {"c", "c"}}, nil
	}), cases)
	if rs[4].Rank != 0 || rs[4].Insert != "a(${1:})" || rs[5].Rank != -1 {
		t.Errorf("call snippets scored wrong: %+v %+v", rs[4], rs[5])
	}
	s := Summarize(rs)
	if s.N != 6 || s.Top1 != 2 || s.Top5 != 3 || s.Errors != 2 || s.Crashes != 1 {
		t.Fatalf("unexpected stats %+v", s)
	}
	var buf bytes.Buffer
	Report(&buf, []string{"x"}, map[string][]Result{"x": rs}, nil)
	if !strings.Contains(buf.String(), "call-arg") || !strings.Contains(buf.String(), "2(1!)") {
		t.Errorf("report misses kinds or crashes:\n%s", buf.String())
	}
}

// TestFastCorpus runs lsplite through Server.Handle on every case of the fast
// corpus, and checks that the recorded gopls baseline is up to date. The
// numbers are reported by `go run ./cmd/complharness` (part of make test).
func TestFastCorpus(t *testing.T) {
	imp := testImporter(t)
	progs, err := Corpus("../..")
	if err != nil {
		t.Fatal(err)
	}
	cases := GenerateAll(progs, imp)
	if again := GenerateAll(progs, imp); !reflect.DeepEqual(cases, again) {
		t.Fatal("generator is not deterministic")
	}
	b, err := LoadBaseline("testdata/gopls-baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Matches(cases); err != nil {
		t.Fatal(err)
	}
	l, err := NewLsplite(testArchive(t))
	if err != nil {
		t.Fatal(err)
	}
	rs := Run(l, cases)
	if s := Summarize(rs); s.Errors > 0 {
		for _, r := range rs {
			if r.Err != "" {
				t.Errorf("%s: %s", r.ID, r.Err)
			}
		}
	}
	floor, err := LoadFloor("testdata/lsplite-floor.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := floor.Check(rs); err != nil {
		t.Error(err)
	}
}

func TestFloorCheck(t *testing.T) {
	rs := []Result{{ID: "a:1:1:ident", Rank: 0}, {ID: "a:1:2:ident", Rank: 3}, {ID: "a:1:3:ident", Rank: -1}}
	f := NewFloor(rs)
	if got := f["ident"]; got != (FloorEntry{Cases: 3, Top1: 1, Top5: 2}) {
		t.Fatalf("NewFloor: %+v", got)
	}
	if better, err := f.Check(rs); err != nil || len(better) != 0 {
		t.Fatalf("same results: %v %v", better, err)
	}
	worse := slices.Clone(rs)
	worse[0].Rank = 1
	if _, err := f.Check(worse); err == nil || !strings.Contains(err.Error(), "ident: top-1 0 (floor 1)") {
		t.Fatalf("drop not reported: %v", err)
	}
	better := slices.Clone(rs)
	better[2].Rank = 0
	if b, err := f.Check(better); err != nil || len(b) != 2 { // ident and all
		t.Fatalf("improvement: %v %v", b, err)
	}
	if _, err := f.Check(rs[:2]); err == nil || !strings.Contains(err.Error(), "corpus changed") {
		t.Fatalf("case count change not reported: %v", err)
	}
}

// TestGoplsClient checks the gopls driver on a few cases. Opt-in, since it
// needs gopls: GOPLS=$(go env GOPATH)/bin/gopls go test ./internal/complharness
func TestGoplsClient(t *testing.T) {
	path := os.Getenv("GOPLS")
	if path == "" {
		t.Skip("GOPLS not set")
	}
	if _, err := exec.LookPath(path); err != nil {
		t.Fatal(err)
	}
	goSum, err := os.ReadFile("../../go.sum")
	if err != nil {
		t.Fatal(err)
	}
	g, err := StartGopls(path, goSum)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	var cases []Case
	for _, c := range Generate("s.go", sample, testImporter(t)) {
		if c.Kind == KindSelectorPkg || c.Kind == KindSelectorField {
			cases = append(cases, c)
		}
	}
	for _, r := range Run(g, cases) {
		if r.Err != "" || r.Rank < 0 || r.Rank >= 5 {
			t.Errorf("%s: gopls ranked %q at %d (top %q, err %q)", r.ID, r.Expected, r.Rank, r.Top, r.Err)
		}
	}
}
