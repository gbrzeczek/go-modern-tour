package lsplite

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16Units(s string) []uint16  { return utf16.Encode([]rune(s)) }
func utf16Decode(u []uint16) []rune { return utf16.Decode(u) }

func signatureAt(t *testing.T, src string) *SignatureHelp {
	t.Helper()
	text, pos := cut(t, src)
	s := openServer(t, text)
	var sh *SignatureHelp
	call(t, s, "textDocument/signatureHelp", pos, map[string]any{"context": map[string]any{"triggerKind": 2, "triggerCharacter": "("}}, &sh)
	return sh
}

// activeLabel returns the label and the text of the active parameter.
func activeLabel(sh *SignatureHelp) (string, string) {
	sig := sh.Signatures[0]
	if sig.ActiveParameter < 0 || sig.ActiveParameter >= len(sig.Parameters) {
		return sig.Label, ""
	}
	l := sig.Parameters[sig.ActiveParameter].Label
	u := utf16Units(sig.Label)
	return sig.Label, string(utf16Decode(u[l[0]:l[1]]))
}

func TestSignatureHelp(t *testing.T) {
	const prelude = "package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n\t\"slices\"\n)\n\n" +
		"type T struct{}\n\nfunc (T) Greet(name string, times int) (string, error) { return \"\", nil }\n\n" +
		"func sum(base int, xs ...int) int { return base }\n\n" +
		"// héllo has non-ASCII names.\nfunc héllo(𝒳 string, b bool) {}\n\n"
	tests := []struct {
		name, src     string // src is appended to prelude; | is the cursor
		label, active string
	}{
		{"first argument", "func main() {\n\tfmt.Printf(|)\n}\n",
			"Printf(format string, a ...any) (n int, err error)", "format string"},
		{"after a comma", "func main() {\n\tfmt.Printf(\"%d\", |)\n}\n",
			"Printf(format string, a ...any) (n int, err error)", "a ...any"},
		{"variadic: later arguments stay on the last parameter", "func main() {\n\t_ = sum(1, 2, 3, |)\n}\n",
			"sum(base int, xs ...int) int", "xs ...int"},
		{"inside an argument", "func main() {\n\t_ = sum(1, 2|)\n}\n",
			"sum(base int, xs ...int) int", "xs ...int"},
		{"in the middle of the first", "func main() {\n\t_ = strings.Repeat(\"a|b\", 2)\n}\n",
			"Repeat(s string, count int) string", "s string"},
		{"method", "func main() {\n\tvar t T\n\tt.Greet(\"x\", |)\n}\n",
			"Greet(name string, times int) (string, error)", "times int"},
		{"too many arguments: none active", "func main() {\n\tstrings.Repeat(\"a\", 1, |)\n}\n",
			"Repeat(s string, count int) string", ""},
		{"nested: the inner call", "func main() {\n\tfmt.Println(strings.ToUpper(|))\n}\n",
			"ToUpper(s string) string", "s string"},
		{"nested: back in the outer call", "func main() {\n\tfmt.Println(strings.ToUpper(\"a\"), |)\n}\n",
			"Println(a ...any) (n int, err error)", "a ...any"},
		{"unfinished line", "func main() {\n\tfmt.Printf(\"%d %d\", 1, |\n}\n",
			"Printf(format string, a ...any) (n int, err error)", "a ...any"},
		{"unfinished line, first argument", "func main() {\n\tx := strings.Repeat(|\n\t_ = x\n}\n",
			"Repeat(s string, count int) string", "s string"},
		{"builtin", "func main() {\n\ts := []int{}\n\ts = append(s, |)\n}\n",
			"append(slice []Type, elems ...Type) []Type", "elems ...Type"},
		{"builtin with grouped parameters", "func main() {\n\tcopy(nil, |)\n}\n",
			"copy(dst []Type, src []Type) int", "src []Type"},
		{"generic function, instantiated", "func main() {\n\t_ = slices.Contains([]string{\"a\"}, \"b|\")\n}\n",
			"Contains(s []string, v string) bool", "v string"},
		{"generic function, not inferred yet", "func main() {\n\t_ = slices.Contains([]string{\"a\"}, |)\n}\n",
			"Contains[S ~[]E, E comparable](s S, v E) bool", "v E"},
		{"function value", "func main() {\n\tf := func(n int) {}\n\tf(|)\n}\n",
			"f(n int)", "n int"},
		{"UTF-16 offsets", "func main() {\n\théllo(\"\", |)\n}\n",
			"héllo(𝒳 string, b bool)", "b bool"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sh := signatureAt(t, prelude+tt.src)
			if sh == nil || len(sh.Signatures) != 1 {
				t.Fatalf("no signature: %+v", sh)
			}
			label, active := activeLabel(sh)
			if label != tt.label || active != tt.active {
				t.Errorf("got %q (active %q), want %q (active %q)", label, active, tt.label, tt.active)
			}
		})
	}
}

func TestSignatureHelpNone(t *testing.T) {
	for _, src := range []string{
		"package main\n\nfunc main() {\n\tx := 1|\n\t_ = x\n}\n",                           // not in a call
		"package main\n\nfunc main() {\n\tprintln(1)|\n}\n",                                // after the call
		"package main\n\nfunc main() {\n\t_ = int64(|1)\n}\n",                              // a conversion
		"package main\n\nfunc main() {\n\tgo func() {\n\t\tx := 1|\n\t\t_ = x\n\t}()\n}\n", // in a func literal's body
		"package main\n\nfunc main() {\n\tprin|tln(1)\n}\n",                                // on the name
	} {
		if sh := signatureAt(t, src); sh != nil {
			t.Errorf("%q: unexpected signature %+v", src, sh)
		}
	}
	// The capability is advertised.
	s := New(func(string) {})
	if r := s.Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); !strings.Contains(r, `"signatureHelpProvider":{"triggerCharacters":["(",","]}`) {
		t.Errorf("signatureHelpProvider not advertised: %s", r)
	}
}

// TestSignatureHelpEveryOffset asks for signature help at every offset of a
// program, as is and with the rest of the line deleted, to catch panics.
func TestSignatureHelpEveryOffset(t *testing.T) {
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
				SignatureHelpAt(text, off, imp, nil, nil)
			}()
		}
	}
}

// BenchmarkSignatureHelp measures didChange + signatureHelp on an unfinished
// line of a Tour-sized program, as the editor sends them after a ",".
func BenchmarkSignatureHelp(b *testing.B) {
	tour, err := os.ReadFile("testdata/valid/tour.go")
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile("../../web/src/lsp/typedata.bin")
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	src := strings.Replace(string(tour), "\tpic.Show(Pic)\n", "\tpic.Show(Pic)\n\tfmt.Printf(\"%v\", |\n", 1)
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
	req := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"textDocument/signatureHelp","params":{"textDocument":{"uri":"file:///main.go"},"position":{"line":%d,"character":%d}}}`, pos.Line, pos.Character)
	s.Handle(string(change))
	if r := s.Handle(req); !strings.Contains(r, `"activeParameter":1`) {
		b.Fatalf("unexpected response %s", r)
	}
	b.ResetTimer()
	for range b.N {
		s.Handle(string(change))
		s.Handle(req)
	}
}
