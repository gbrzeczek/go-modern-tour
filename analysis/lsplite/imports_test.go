package lsplite

import (
	"encoding/json"
	"go/format"
	"slices"
	"strings"
	"testing"
)

// importOf returns the import path an unimported item would add ("" if
// none), read from its detail.
func importOf(it CompletionItem) string {
	if len(it.AdditionalTextEdits) == 0 {
		return ""
	}
	d := it.Detail
	if i := strings.Index(d, `(from "`); i >= 0 {
		d = d[i+len("(from "):]
		d = strings.TrimSuffix(d, ")")
	}
	return strings.Trim(d, `"`)
}

func TestImportEdit(t *testing.T) {
	const body = "\nfunc main() {}\n"
	tests := []struct{ name, imports, path, want string }{
		{"no imports", "", "strings", "import \"strings\"\n"},
		{"single becomes a block", "import \"fmt\"\n", "strings", "import (\n\t\"fmt\"\n\t\"strings\"\n)\n"},
		{"single, new one first", "import \"strings\"\n", "fmt", "import (\n\t\"fmt\"\n\t\"strings\"\n)\n"},
		{"single named import kept", "import str \"strings\"\n", "fmt", "import (\n\t\"fmt\"\n\tstr \"strings\"\n)\n"},
		{"single, other group", "import \"fmt\"\n", "golang.org/x/tour/pic", "import (\n\t\"fmt\"\n\n\t\"golang.org/x/tour/pic\"\n)\n"},
		{"block, sorted in the middle", "import (\n\t\"fmt\"\n\t\"os\"\n)\n", "math", "import (\n\t\"fmt\"\n\t\"math\"\n\t\"os\"\n)\n"},
		{"block, first", "import (\n\t\"fmt\"\n\t\"os\"\n)\n", "errors", "import (\n\t\"errors\"\n\t\"fmt\"\n\t\"os\"\n)\n"},
		{"block, last", "import (\n\t\"fmt\"\n\t\"os\"\n)\n", "time", "import (\n\t\"fmt\"\n\t\"os\"\n\t\"time\"\n)\n"},
		{"block, new group after the standard library", "import (\n\t\"fmt\"\n)\n", "golang.org/x/tour/wc",
			"import (\n\t\"fmt\"\n\n\t\"golang.org/x/tour/wc\"\n)\n"},
		{"block, new standard library group", "import (\n\t\"golang.org/x/tour/pic\"\n)\n", "fmt",
			"import (\n\t\"fmt\"\n\n\t\"golang.org/x/tour/pic\"\n)\n"},
		{"block with groups: standard library", "import (\n\t\"fmt\"\n\n\t\"golang.org/x/tour/pic\"\n)\n", "strings",
			"import (\n\t\"fmt\"\n\t\"strings\"\n\n\t\"golang.org/x/tour/pic\"\n)\n"},
		{"block with groups: other", "import (\n\t\"fmt\"\n\n\t\"golang.org/x/tour/pic\"\n)\n", "golang.org/x/tour/wc",
			"import (\n\t\"fmt\"\n\n\t\"golang.org/x/tour/pic\"\n\t\"golang.org/x/tour/wc\"\n)\n"},
		{"empty block", "import ()\n", "fmt", "import (\n\t\"fmt\"\n)\n"},
		{"several single imports", "import \"fmt\"\nimport \"os\"\n", "strings", "import \"fmt\"\nimport \"os\"\nimport \"strings\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\n\n" + tt.imports + body
			if tt.imports == "" {
				src = "package main\n" + body
			}
			a := Check(src, nil)
			e, ok := importEdit(a, src, len(src), tt.path)
			if !ok {
				t.Fatal("no edit")
			}
			got := applyEdits(src, []TextEdit{e})
			if want := "package main\n\n" + tt.want + body; got != want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
			if f, err := format.Source([]byte(got)); err != nil || string(f) != got {
				t.Errorf("not gofmt-clean (%v):\n%s", err, f)
			}
		})
	}
}

func TestCompleteUnimported(t *testing.T) {
	const pre = "package main\n\nimport \"fmt\"\n\nfunc main() {\n\t"
	const post = "\n\tfmt.Println()\n}\n"

	// Members of an unimported package, with the import and a call snippet.
	items := completeAt(t, pre+"strings.ToU|"+post)
	if len(items) == 0 || items[0].Label != "ToUpper" {
		t.Fatalf("want ToUpper first, got %q", labels(items))
	}
	it := items[0]
	if it.InsertText != "ToUpper(${1:})" || it.Detail != `func(s string) string (from "strings")` {
		t.Errorf("unexpected item %+v", it)
	}
	text, _ := cut(t, pre+"strings.ToU|"+post)
	if got := applyEdits(text, it.AdditionalTextEdits); !strings.Contains(got, "import (\n\t\"fmt\"\n\t\"strings\"\n)\n") {
		t.Errorf("import not added:\n%s", got)
	}

	// Packages sharing a name: the most common first.
	var order []string
	for _, it := range completeAt(t, pre+"rand.In|"+post) {
		if it.Label == "Int" {
			order = append(order, importOf(it))
		}
	}
	if want := []string{"math/rand", "crypto/rand", "math/rand/v2"}; !slices.Equal(order, want) {
		t.Errorf("rand.Int from %q, want %q", order, want)
	}
	items = completeAt(t, pre+"rand.|"+post)
	if len(items) == 0 || importOf(items[0]) != "math/rand" {
		t.Errorf("rand.▮: want math/rand's members first, got %+v", items[:min(3, len(items))])
	}

	// A type position offers only types.
	for _, it := range completeAt(t, pre+"var r rand.|"+post) {
		if it.Kind == kindFunction || it.Kind == kindVariable || it.Kind == kindConstant {
			t.Errorf("non-type %s offered in a type position", it.Label)
		}
	}

	// Something in scope with the package's name: no import.
	if got := completeAt(t, pre+"rand := 1\n\t_ = rand\n\trand.|"+post); len(got) != 0 {
		t.Errorf("rand is a local variable, got %q", labels(got))
	}
	// An imported package is completed as usual, without edits.
	for _, it := range completeAt(t, pre+"fmt.Pr|"+post) {
		if len(it.AdditionalTextEdits) > 0 {
			t.Errorf("%s: unexpected edits", it.Label)
		}
	}

	// Package names to import, with a typed prefix only.
	items = completeAt(t, pre+"x := stri|"+post)
	i := slices.IndexFunc(items, func(it CompletionItem) bool { return it.Label == "strings" })
	if i < 0 || importOf(items[i]) != "strings" || items[i].Kind != kindModule {
		t.Errorf("want strings offered for import, got %+v", items)
	}
	if j := slices.Index(labels(items), "string"); j < 0 || j > i {
		t.Errorf("the type string should rank above the package strings: %q", labels(items))
	}
	for _, it := range completeAt(t, pre+"x := |"+post) {
		if len(it.AdditionalTextEdits) > 0 {
			t.Errorf("%s offered for import without a prefix", it.Label)
		}
	}
	// An imported package's name is not offered again.
	for _, it := range completeAt(t, pre+"fm|"+post) {
		if it.Label == "fmt" && len(it.AdditionalTextEdits) > 0 {
			t.Error("fmt is already imported")
		}
	}
}

func TestAddImportFix(t *testing.T) {
	var diags []Diagnostic
	s := New(func(msg string) {
		var n struct {
			Params struct {
				Diagnostics []Diagnostic `json:"diagnostics"`
			} `json:"params"`
		}
		json.Unmarshal([]byte(msg), &n)
		diags = n.Params.Diagnostics
	})
	testImporter(t)
	if err := s.SetTypeData(archive); err != nil {
		t.Fatal(err)
	}
	src := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(strings.ToUpper(\"a\"), rand.Intn(3))\n\tvar x undefinedName\n\t_ = x\n}\n"
	open, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen",
		"params": map[string]any{"textDocument": map[string]any{"uri": "file:///main.go", "text": src}}})
	s.Handle(string(open))
	if len(diags) != 3 || strings.Contains(string(mustJSON(diags)), "fixes") {
		t.Fatalf("before the index: want 3 diagnostics without fixes, got %s", mustJSON(diags))
	}
	if err := s.SetImportIndex(importIndex); err != nil { // republishes
		t.Fatal(err)
	}
	titles := map[string][]string{}
	for _, d := range diags {
		var data struct {
			Fixes []Fix `json:"fixes"`
		}
		json.Unmarshal(mustJSON(d.Data), &data)
		for _, f := range data.Fixes {
			titles[d.Message] = append(titles[d.Message], f.Title)
		}
	}
	want := map[string][]string{
		"undefined: strings": {`Add import "strings"`},
		"undefined: rand":    {`Add import "math/rand"`, `Add import "crypto/rand"`, `Add import "math/rand/v2"`},
	}
	if string(mustJSON(titles)) != string(mustJSON(want)) {
		t.Errorf("fixes %s, want %s", mustJSON(titles), mustJSON(want))
	}
	// The same fixes through textDocument/codeAction.
	var actions []struct {
		Title string `json:"title"`
		Edit  struct {
			Changes map[string][]TextEdit `json:"changes"`
		} `json:"edit"`
	}
	pos := PositionOf(src, strings.Index(src, "strings."))
	call(t, s, "textDocument/codeAction", pos, map[string]any{"range": Range{Start: pos, End: pos}, "context": map[string]any{"diagnostics": []any{}}}, &actions)
	if len(actions) != 1 || actions[0].Title != `Add import "strings"` {
		t.Fatalf("code actions: %+v", actions)
	}
	fixed := applyEdits(src, actions[0].Edit.Changes["file:///main.go"])
	if !strings.HasPrefix(fixed, "package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n") {
		t.Errorf("fix result:\n%s", fixed)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
