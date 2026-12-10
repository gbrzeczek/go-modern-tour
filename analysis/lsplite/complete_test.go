package lsplite

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// completeAt opens src (with "|" marking the cursor) in a server with type
// data and returns the completion items, best first, all through
// Server.Handle with JSON-RPC strings.
func completeAt(t *testing.T, src string) []CompletionItem {
	t.Helper()
	cursor := strings.Index(src, "|")
	if cursor < 0 {
		t.Fatal("no cursor in source")
	}
	text := src[:cursor] + src[cursor+1:]
	s := New(func(string) {})
	testImporter(t) // generates the archive once
	if err := s.SetTypeData(archive); err != nil {
		t.Fatal(err)
	}
	s.Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	open, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen",
		"params": map[string]any{"textDocument": map[string]any{"uri": "file:///main.go", "text": text}}})
	s.Handle(string(open))
	pos := PositionOf(text, cursor)
	r := s.Handle(fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///main.go"},"position":{"line":%d,"character":%d}}}`, pos.Line, pos.Character))
	var resp struct {
		Result CompletionList `json:"result"`
	}
	if err := json.Unmarshal([]byte(r), &resp); err != nil {
		t.Fatalf("bad response %s: %v", r, err)
	}
	return resp.Result.Items
}

func labels(items []CompletionItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Label)
	}
	return out
}

func TestComplete(t *testing.T) {
	const prelude = "package main\n\nimport (\n\t\"fmt\"\n\t\"time\"\n)\n\n" +
		"type T struct {\n\tName string\n\tage  int\n}\n\nfunc (T) Hello() string { return \"hi\" }\n\n" +
		"func say(s string) { fmt.Println(s) }\n\n"
	tests := []struct {
		name  string
		src   string // appended to prelude; "|" is the cursor
		first []string
		has   []string
		not   []string
	}{
		{name: "package member with prefix", src: "func main() {\n\tfmt.Pri|\n}\n",
			first: []string{"Print", "Printf", "Println"}, not: []string{"Sprint"}},
		{name: "package members, nothing typed", src: "func main() {\n\tfmt.|\n}\n",
			has: []string{"Println", "Stringer"}, not: []string{"newPrinter"}},
		{name: "fields before methods", src: "func main() {\n\tvar t T\n\tt.|\n}\n",
			first: []string{"age", "Name", "Hello"}},
		{name: "expected type of a call argument", src: "func main() {\n\tn := 1\n\tmsg := \"a\"\n\tsay(|)\n\t_ = n\n}\n",
			first: []string{"msg"}},
		{name: "expected type of a return value", src: "func f() T {\n\tn := 1\n\tt := T{}\n\t_ = n\n\treturn |\n}\nfunc main() {}\n",
			first: []string{"t"}},
		{name: "only types in a type position", src: "func main() {\n\tvar x |\n}\n",
			has: []string{"int", "string", "T", "fmt", "map"}, not: []string{"main", "say", "len"}},
		{name: "type position via a package", src: "func main() {\n\tvar d time.D|\n}\n",
			first: []string{"Duration"}, not: []string{"Date"}},
		{name: "struct literal keys are the fields", src: "func main() {\n\t_ = T{N|: \"x\"}\n}\n",
			first: []string{"Name"}, not: []string{"new", "nil"}},
		{name: "not declared yet", src: "func main() {\n\tx := 1\n\t_ = x\n\t|\n\ty := 2\n\t_ = y\n}\n",
			has: []string{"x", "for", "return"}, not: []string{"y"}},
		{name: "unfinished line: brackets closed", src: "func main() {\n\ttime.Sleep(100 * time.Mil|\n}\n",
			first: []string{"Millisecond"}},
		{name: "unfinished line: expected kind", src: "func main() {\n\ttime.Sleep(100 * time.|\n}\n",
			has: []string{"Millisecond"}},
		{name: "unfinished go statement", src: "func main() {\n\tgo sa|\n}\n",
			first: []string{"say"}},
		{name: "nil comparison wants nillable values", src: "func main() {\n\tvar p *T\n\tn := 0\n\t_ = n\n\tif | == nil {\n\t}\n}\n",
			first: []string{"p"}},
		{name: "UTF-16 columns", src: "func main() {\n\ts := \"🌍é\"; fmt.Pri|\n\t_ = s\n}\n",
			first: []string{"Print"}},
		{name: "comment", src: "func main() {\n\t// fmt.|\n}\n"},
		{name: "string", src: "func main() {\n\t_ = \"fmt.|\"\n}\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := labels(completeAt(t, prelude+tc.src))
			if len(tc.first) > 0 && (len(got) < len(tc.first) || !slices.Equal(got[:len(tc.first)], tc.first)) {
				t.Errorf("want first %q, got %q", tc.first, got[:min(len(got), 8)])
			}
			for _, l := range tc.has {
				if !slices.Contains(got, l) {
					t.Errorf("missing %q in %q", l, got[:min(len(got), 20)])
				}
			}
			for _, l := range tc.not {
				if slices.Contains(got, l) {
					t.Errorf("unexpected %q in %q", l, got[:min(len(got), 20)])
				}
			}
			if tc.first == nil && tc.has == nil && len(got) > 0 {
				t.Errorf("want no items, got %q", got[:min(len(got), 8)])
			}
		})
	}
}

func TestCompleteItemFields(t *testing.T) {
	items := completeAt(t, "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Printl|\n}\n")
	if len(items) == 0 {
		t.Fatal("no items")
	}
	it := items[0]
	if it.Label != "Println" || it.Kind != kindFunction || !strings.HasPrefix(it.Detail, "func(a ...any)") || it.SortText != "00000" {
		t.Errorf("unexpected first item %+v", it)
	}
}

// BenchmarkComplete measures what the editor does per keystroke with the
// completion list open: didChange, then completion (warm import cache).
func BenchmarkComplete(b *testing.B) {
	src := "package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\nfunc main() {\n\tfor _, w := range strings.Fields(\"a b\") {\n\t\tfmt.Println(strings.|\n\t}\n}\n"
	data, err := os.ReadFile("../../web/src/lsp/typedata.bin")
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	s := New(func(string) {})
	if err := s.SetTypeData(data); err != nil {
		b.Fatal(err)
	}
	cursor := strings.Index(src, "|")
	text := src[:cursor] + src[cursor+1:]
	change, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange",
		"params": map[string]any{"textDocument": map[string]any{"uri": "file:///main.go"},
			"contentChanges": []map[string]any{{"text": text}}}})
	pos := PositionOf(text, cursor)
	req := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///main.go"},"position":{"line":%d,"character":%d}}}`, pos.Line, pos.Character)
	s.Handle(string(change))
	if r := s.Handle(req); !strings.Contains(r, `"Fields"`) {
		b.Fatalf("unexpected response %s", r)
	}
	b.ResetTimer()
	for range b.N {
		s.Handle(string(change))
		s.Handle(req)
	}
}

// TestCompleteEveryOffset completes at every offset of a program, as is and
// with the rest of the line deleted (an unfinished line), to catch panics on
// odd positions: comments, strings, keywords, between tokens.
func TestCompleteEveryOffset(t *testing.T) {
	imp := testImporter(t)
	b, err := os.ReadFile("testdata/valid/modern.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for off := 0; off <= len(src); off++ {
		if !utf8Boundary(src, off) {
			continue
		}
		end := off + max(strings.IndexByte(src[off:], '\n'), 0)
		for _, text := range []string{src, src[:off] + src[end:]} {
			func() {
				defer func() {
					if p := recover(); p != nil {
						t.Fatalf("offset %d (%v): panic: %v", off, PositionOf(text, off), p)
					}
				}()
				Complete(text, off, imp, nil)
			}()
		}
	}
}
