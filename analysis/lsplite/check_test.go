package lsplite

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"go-modernized-tour/analysis/internal/gendata"
)

var (
	archiveOnce sync.Once
	archive     []byte
	archiveErr  error
	importIndex []byte            // the auto-import index, generated with archive
	testDocs    map[string][]byte // doc files by name, generated with archive
)

// testImporter returns an importer over freshly generated type data, so tests
// never depend on a stale build output.
func testImporter(t *testing.T) *Importer {
	t.Helper()
	archiveOnce.Do(func() {
		var o *gendata.Output
		if o, archiveErr = gendata.GenerateAll(".", gendata.Packages); archiveErr == nil {
			archive, importIndex, testDocs = o.Archive, o.Imports, o.Docs
		}
	})
	if archiveErr != nil {
		t.Fatalf("generating type data: %v", archiveErr)
	}
	imp, err := NewImporter(archive)
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

// diagLines renders diagnostics as "line:col: msg" with byte columns, the
// compiler's format.
func diagLines(src string, ds []Diagnostic) []string {
	var out []string
	for _, d := range ds {
		off := OffsetOf(src, d.Range.Start)
		col := off - strings.LastIndexByte(src[:off], '\n')
		msg, _, _ := strings.Cut(d.Message, "\n") // the compiler indents continuation lines
		out = append(out, fmt.Sprintf("%d:%d: %s", d.Range.Start.Line+1, col, msg))
	}
	sort.Strings(out)
	return out
}

// lessonErrors lists the lesson programs that don't compile on purpose,
// with their errors: exercise stubs the reader completes, and lessons
// that demonstrate an error (an unexported name, a pointer receiver).
// Every other lesson program must check clean. The errors must also match
// the compiler's (TestLessonErrorsMatchCompiler).
var lessonErrors = map[string][]string{
	"basics/exported-names.go":                        {"9:19: undefined: math.pi"},
	"concurrency/exercise-equivalent-binary-trees.go": {"11:6: missing function body", "7:6: missing function body"},
	"flowcontrol/exercise-loops-and-functions.go":     {"8:1: missing return"},
	"methods/exercise-images.go":                      {"9:16: cannot use m (variable of struct type Image) as image.Image value in argument to pic.ShowImage: Image does not implement image.Image (missing method At)"},
	"methods/exercise-reader.go":                      {"10:18: cannot use MyReader{} (value of struct type MyReader) as io.Reader value in argument to reader.Validate: MyReader does not implement io.Reader (missing method Read)"},
	"methods/exercise-rot-reader.go":                  {"16:21: cannot use &r (value of type *rot13Reader) as io.Reader value in argument to io.Copy: *rot13Reader does not implement io.Reader (missing method Read)"},
	"methods/interfaces.go":                           {"22:6: cannot use v (variable of struct type Vertex) as Abser value in assignment: Vertex does not implement Abser (method Abs has pointer receiver)"},
	"moretypes/exercise-fibonacci-closure.go":         {"8:1: missing return"},
	"moretypes/exercise-slices.go":                    {"6:1: missing return"},
}

const lessonDir = "../../web/src/content/code/"

func TestValidProgramsCheckClean(t *testing.T) {
	imp := testImporter(t)
	files, _ := filepath.Glob(lessonDir + "*/*.go")
	more, _ := filepath.Glob("testdata/valid/*.go")
	if len(files) < 90 {
		t.Fatalf("expected the Tour's lesson programs, found %d (run make content)", len(files))
	}
	files = append(files, more...)
	seen := map[string]bool{}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		rel := strings.TrimPrefix(filepath.ToSlash(f), lessonDir)
		want, broken := lessonErrors[rel]
		seen[rel] = broken
		got := diagLines(string(src), Check(string(src), imp).Diagnostics)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: diagnostics differ\n got:\n  %s\nwant:\n  %s", f, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
	}
	for rel := range lessonErrors {
		if !seen[rel] {
			t.Errorf("lessonErrors lists %s, which is not a lesson program", rel)
		}
	}
}

// TestLessonErrorsMatchCompiler compares the deliberate errors of lesson
// programs with go build.
func TestLessonErrorsMatchCompiler(t *testing.T) {
	imp := testImporter(t)
	dir := oracleDir(t)
	for rel := range lessonErrors {
		t.Run(rel, func(t *testing.T) {
			src, err := os.ReadFile(lessonDir + rel)
			if err != nil {
				t.Fatal(err)
			}
			compareWithCompiler(t, imp, dir, strings.NewReplacer("/", "-", ".", "-").Replace(rel), string(src))
		})
	}
}

// brokenPrograms each contain type errors. The compiler is the oracle: our
// diagnostics must match `go build` line, column and message.
var brokenPrograms = map[string]string{
	"unused": `package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	x := 1
	fmt.Println(strings.ToUpper("hi"))
}
`,
	"undefined": `package main

import "fmt"

func main() {
	fmt.Println(y)
	fmt.Printn("x")
}
`,
	"mismatch": `package main

import (
	"fmt"
	"math"
)

func add(a, b int) int { return a + b }

func main() {
	var s string = 1
	fmt.Println(add(1), s+1, math.Sqrt("2"))
	n, err := add(1, 2)
	_, _ = n, err
}
`,
	"returns": `package main

func f(x int) int {
	if x > 0 {
		return 1
	}
}

func main() { f(1) }
`,
	"interfaces": `package main

import (
	"fmt"
	"io"
)

type T struct{}

func (T) Read() {}

func main() {
	var r io.Reader = T{}
	fmt.Println(r)
	if 1 {
	}
}
`,
	"generics": `package main

import "fmt"

type Number interface{ ~int | ~float64 }

func Sum[T Number](xs []T) (s T) {
	for _, x := range xs {
		s += x
	}
	return s
}

func main() {
	fmt.Println(Sum([]string{"a"}))
}
`,
	"tour": `package main

import (
	"golang.org/x/tour/pic"
	"golang.org/x/tour/tree"
)

func Pic(dx, dy int) [][]int { return nil }

func main() {
	pic.Show(Pic)
	t := tree.New(1)
	t.Value = "x"
}
`,
	"nobody": `package main

func Walk(n int)

func main() { Walk(1) }
`,
	"stdlib": `package main

import (
	"sync"
	"time"
)

func main() {
	var mu sync.Mutex
	mu.Lock(1)
	d := time.Second * 1.5
	var t time.Time
	_ = t.wall
	_ = d
}
`,
}

var goBuildLine = regexp.MustCompile(`main\.go:(\d+:\d+: .*)`)

// columnMayDiffer lists messages that go/types deliberately places at a
// different column than types2 (the compiler's copy): e.g. "not enough
// arguments" at the closing paren rather than the last argument. gopls shows
// the go/types position too. For these only line and message must match.
var columnMayDiffer = regexp.MustCompile(`^\d+:\d+: (not enough arguments in call|.* does not satisfy )`)

var lineCol = regexp.MustCompile(`^(\d+):\d+:`)

func normalize(lines []string) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		if columnMayDiffer.MatchString(l) {
			l = lineCol.ReplaceAllString(l, "$1:*:")
		}
		out[i] = l
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// compilerErrors builds src with the go command (for the Playground's
// platform) and returns its errors as "line:col: msg".
func compilerErrors(t *testing.T, dir, name, src string) []string {
	t.Helper()
	pkgDir := filepath.Join(dir, name)
	os.MkdirAll(pkgDir, 0o755)
	if err := os.WriteFile(filepath.Join(pkgDir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	// -e: report all errors; OMIT: the build tag Tour sources carry.
	cmd := exec.Command("go", "build", "-tags=OMIT", "-gcflags=-e", "-o", os.DevNull, "./"+pkgDir)
	cmd.Env = append(os.Environ(), gendata.Target...)
	out, err := cmd.CombinedOutput()
	var errs []string
	for _, m := range goBuildLine.FindAllStringSubmatch(string(out), -1) {
		errs = append(errs, m[1])
	}
	if err != nil && len(errs) == 0 {
		t.Fatalf("go build failed without type errors:\n%s", out)
	}
	return errs
}

func compareWithCompiler(t *testing.T, imp *Importer, dir, name, src string) {
	t.Helper()
	want := compilerErrors(t, dir, name, src)
	got := diagLines(src, Check(src, imp).Diagnostics)
	if normalize(got) != normalize(want) {
		t.Errorf("diagnostics differ from go build\n got:\n  %s\nwant:\n  %s",
			strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func oracleDir(t *testing.T) string {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not available")
	}
	dir, err := os.MkdirTemp("testdata", "oracle-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestTypeErrorsMatchCompiler(t *testing.T) {
	imp := testImporter(t)
	dir := oracleDir(t)
	for name, src := range brokenPrograms {
		t.Run(name, func(t *testing.T) {
			if len(compilerErrors(t, dir, name, src)) == 0 {
				t.Fatal("go build reported no errors; the case is not broken")
			}
			compareWithCompiler(t, imp, dir, name, src)
		})
	}
}

// TestTourCorpus checks every program of the real Tour of Go against the
// compiler. Opt-in, since it needs the x/website sources:
//
//	go mod download golang.org/x/website@latest   # from a scratch module
//	TOUR_DIR=$(go env GOMODCACHE)/golang.org/x/website@<version>/_content/tour go test ./lsplite -run TourCorpus
func TestTourCorpus(t *testing.T) {
	root := os.Getenv("TOUR_DIR")
	if root == "" {
		t.Skip("TOUR_DIR not set")
	}
	imp := testImporter(t)
	dir := oracleDir(t)
	var files []string
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if len(files) == 0 {
		t.Fatalf("no .go files under %s", root)
	}
	for i, f := range files {
		rel, _ := filepath.Rel(root, f)
		t.Run(rel, func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			compareWithCompiler(t, imp, dir, fmt.Sprint("p", i), string(src))
		})
	}
	t.Logf("checked %d Tour programs", len(files))
}

func TestUnknownImport(t *testing.T) {
	src := "package main\n\nimport \"github.com/x/y\"\n\nfunc main() { y.Z() }\n"
	d := Check(src, testImporter(t)).Diagnostics
	if len(d) == 0 || !strings.Contains(d[0].Message, "not available in the tour") || d[0].Range.Start.Line != 2 {
		t.Fatalf("unexpected diagnostics: %+v", d)
	}
}

func TestSyntaxErrorsSuppressTypeErrors(t *testing.T) {
	src := "package main\n\nimport \"os\"\n\nfunc main() {\n\tos.Exit(1)\n\tx := \n}\n"
	a := Check(src, testImporter(t))
	for _, d := range a.Diagnostics {
		if d.Source != "syntax" {
			t.Errorf("type error reported alongside syntax errors: %+v", d)
		}
	}
	if a.Pkg == nil || a.Info == nil || len(a.Info.Uses) == 0 {
		t.Error("type information should still be computed")
	}
}

func applyEdits(src string, edits []TextEdit) string {
	// Apply back to front so earlier offsets stay valid.
	sort.Slice(edits, func(i, j int) bool { return before(edits[j].Range.Start, edits[i].Range.Start) })
	for _, e := range edits {
		start, end := OffsetOf(src, e.Range.Start), OffsetOf(src, e.Range.End)
		src = src[:start] + e.NewText + src[end:]
	}
	return src
}

func TestRemoveUnusedImportFix(t *testing.T) {
	imp := testImporter(t)
	cases := []struct{ name, src, want string }{
		{"single",
			"package main\n\nimport \"os\"\n\nfunc main() {}\n",
			"package main\n\nfunc main() {}\n"},
		{"grouped",
			"package main\n\nimport (\n\t\"fmt\"\n\t\"os\" // files\n)\n\nfunc main() { fmt.Println() }\n",
			"package main\n\nimport (\n\t\"fmt\"\n)\n\nfunc main() { fmt.Println() }\n"},
		{"grouped-only",
			"package main\n\nimport (\n\t\"os\"\n)\n\nfunc main() {}\n",
			"package main\n\nfunc main() {}\n"},
		{"named",
			"package main\n\nimport (\n\t\"fmt\"\n\tstr \"strings\"\n)\n\nfunc main() { fmt.Println() }\n",
			"package main\n\nimport (\n\t\"fmt\"\n)\n\nfunc main() { fmt.Println() }\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := Check(c.src, imp)
			if len(a.Diagnostics) != 1 {
				t.Fatalf("want 1 diagnostic, got %+v", a.Diagnostics)
			}
			if r := a.Diagnostics[0].Range; r.End.Character-r.Start.Character < len(`"os"`) {
				t.Errorf("diagnostic should cover the import spec, got %+v", r)
			}
			data, _ := a.Diagnostics[0].Data.(*diagnosticData)
			if data == nil || len(data.Fixes) != 1 {
				t.Fatalf("no fix on %+v", a.Diagnostics[0])
			}
			if got := applyEdits(c.src, data.Fixes[0].Edits); got != c.want {
				t.Errorf("after fix:\n%s\nwant:\n%s", got, c.want)
			}
			if d := Check(c.want, imp).Diagnostics; len(d) != 0 {
				t.Errorf("fixed program still has errors: %+v", d)
			}
		})
	}
}

func TestCodeActionAndLateTypeData(t *testing.T) {
	var notes []string
	s := New(func(m string) { notes = append(notes, m) })
	s.Handle(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///main.go","text":"package main\n\nimport \"os\"\n\nfunc main() {}\n"}}}`)
	if strings.Contains(notes[0], "imported and not used") {
		t.Fatal("type errors reported before type data was loaded")
	}
	testImporter(t) // ensure archive is generated
	if err := s.SetTypeData(archive); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 || !strings.Contains(notes[1], `\"os\" imported and not used`) {
		t.Fatalf("expected re-check after type data, got %v", notes)
	}
	r := s.Handle(`{"jsonrpc":"2.0","id":3,"method":"textDocument/codeAction","params":{"textDocument":{"uri":"file:///main.go"},"range":{"start":{"line":2,"character":8},"end":{"line":2,"character":8}},"context":{"diagnostics":[]}}}`)
	if !strings.Contains(r, `"kind":"quickfix"`) || !strings.Contains(r, `Remove unused import \"os\"`) {
		t.Fatalf("unexpected codeAction response: %s", r)
	}
}

// BenchmarkCheck measures a full re-check of a Tour-sized program with warm
// imports, the work done on every keystroke. Run under WASM for real numbers:
//
//	env -i PATH="$PATH" HOME="$HOME" GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" -run '^$' -bench Check ./lsplite
func BenchmarkCheck(b *testing.B) {
	src, err := os.ReadFile("testdata/valid/tour.go")
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile("../../web/src/lsp/typedata.bin") // from `make wasm`
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	imp, err := NewImporter(data)
	if err != nil {
		b.Fatal(err)
	}
	Check(string(src), imp) // warm the import cache, as in the editor
	b.ResetTimer()
	for range b.N {
		if d := Check(string(src), imp).Diagnostics; len(d) != 0 {
			b.Fatal(d)
		}
	}
}

// BenchmarkColdImports measures the first check, which decodes every
// imported package from the archive.
func BenchmarkColdImports(b *testing.B) {
	src, _ := os.ReadFile("testdata/valid/tour.go")
	data, err := os.ReadFile("../../web/src/lsp/typedata.bin")
	if err != nil {
		b.Skip("run `make wasm` first:", err)
	}
	for range b.N {
		imp, _ := NewImporter(data)
		Check(string(src), imp)
	}
}
