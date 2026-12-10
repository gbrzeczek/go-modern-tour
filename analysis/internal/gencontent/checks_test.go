package gencontent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wrongSolutions are plausible mistakes each check must catch (the
// program builds and runs, and the check exits 1).
var wrongSolutions = map[string][]string{
	"slices": {
		`func Pic(dx, dy int) [][]uint8 { return make([][]uint8, dx) }`, // rows and columns swapped
		`func Pic(dx, dy int) [][]uint8 {
	p := make([][]uint8, dy)
	for y := range p {
		p[y] = make([]uint8, dy)
	}
	return p
}`,
		`func Pic(dx, dy int) [][]uint8 { var p [][]uint8; return p[:dy] }`, // panics
	},
	"maps": {
		`func WordCount(s string) map[string]int { return map[string]int{"x": 1} }`,
		`func WordCount(s string) map[string]int {
	m := map[string]int{}
	for _, w := range strings.Split(s, " ") {
		m[w]++
	}
	return m
}`,
	},
	"reader": {
		`func (MyReader) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'B'
	}
	return len(b), nil
}`,
		`func (MyReader) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'A'
	}
	return len(b), io.EOF
}`,
		`func (MyReader) Read(b []byte) (int, error) { return 0, nil }`,
	},
	"images": {
		`func (Image) ColorModel() color.Model { return color.RGBAModel }
func (Image) Bounds() image.Rectangle { return image.Rectangle{} }
func (Image) At(x, y int) color.Color { return color.RGBA{} }
func main() { pic.ShowImage(Image{}) }`, // empty
		`func (Image) ColorModel() color.Model { return color.RGBAModel }
func (Image) Bounds() image.Rectangle { return image.Rect(0, 0, 10, 10) }
func (Image) At(x, y int) color.Color { return nil }
func main() { pic.ShowImage(Image{}) }`, // panics while encoding
		`func (Image) ColorModel() color.Model { return color.RGBAModel }
func (Image) Bounds() image.Rectangle { return image.Rect(0, 0, 10, 10) }
func (Image) At(x, y int) color.Color { return color.RGBA{} }
func main() { _ = pic.ShowImage }`, // never shown
	},
	"trees": {
		// Pre-order instead of in-order.
		`func Walk(t *tree.Tree, ch chan int) {
	if t == nil {
		return
	}
	ch <- t.Value
	Walk(t.Left, ch)
	Walk(t.Right, ch)
}
func Same(t1, t2 *tree.Tree) bool { return true }`,
		// Never sends.
		`func Walk(t *tree.Tree, ch chan int) {}
func Same(t1, t2 *tree.Tree) bool { return t1 == t2 }`,
	},
}

func init() {
	wrongSolutions["stringers"] = []string{
		`func (ip IPAddr) String() string { return fmt.Sprintf("%d,%d,%d,%d", ip[0], ip[1], ip[2], ip[3]) }`,
		`func (ip IPAddr) String() string { return fmt.Sprintf("%x.%x.%x.%x", ip[0], ip[1], ip[2], ip[3]) }`,
		`func (ip IPAddr) String() string { return fmt.Sprintf("%d.%d.%d", ip[0], ip[1], ip[2]) }`,
	}
	wrongSolutions["rot13"] = []string{
		// Lower case only.
		`func (r rot13Reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	for i := range p[:n] {
		if 'a' <= p[i] && p[i] <= 'z' {
			p[i] = (p[i]-'a'+13)%26 + 'a'
		}
	}
	return n, err
}`,
		// Drops the bytes that come with an error.
		`func (r *rot13Reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil {
		return 0, err
	}
	for i := range p[:n] {
		switch c := p[i]; {
		case 'a' <= c && c <= 'z':
			p[i] = (c-'a'+13)%26 + 'a'
		case 'A' <= c && c <= 'Z':
			p[i] = (c-'A'+13)%26 + 'A'
		}
	}
	return n, nil
}`,
		// Rotates by 1 (shifts every byte, digits too).
		`func (r rot13Reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	for i := range p[:n] {
		p[i]++
	}
	return n, err
}`,
	}
}

func init() {
	wrongSolutions["loops"] = []string{
		// Ten fixed steps from 1, the exercise's first version: not enough for large x.
		`func Sqrt(x float64) float64 {
	z := 1.0
	for i := 0; i < 10; i++ {
		z -= (z*z - x) / (2 * z)
	}
	return z
}`,
		`func Sqrt(x float64) float64 { return x / 2 }`,
		// Never stops (caught by the time limit).
		`func Sqrt(x float64) float64 {
	z := 1.0
	for z > 0 {
		z -= (z*z - x) / (2 * z)
		z += 1
	}
	return z
}`,
	}
	wrongSolutions["errors"] = []string{
		// The message of the Tour's own solution, not the one the exercise asks for.
		`type ErrNegativeSqrt float64
func (e ErrNegativeSqrt) Error() string { return fmt.Sprintf("Sqrt: negative number %g", float64(e)) }
func Sqrt(x float64) (float64, error) {
	if x < 0 {
		return 0, ErrNegativeSqrt(x)
	}
	return math.Sqrt(x), nil
}`,
		// A plain error instead of ErrNegativeSqrt.
		`type ErrNegativeSqrt float64
func (e ErrNegativeSqrt) Error() string { return fmt.Sprintf("cannot Sqrt negative number: %v", float64(e)) }
func Sqrt(x float64) (float64, error) {
	if x < 0 {
		return 0, fmt.Errorf("cannot Sqrt negative number: %v", x)
	}
	return math.Sqrt(x), nil
}`,
		// No error for negative numbers.
		`type ErrNegativeSqrt float64
func (e ErrNegativeSqrt) Error() string { return fmt.Sprintf("cannot Sqrt negative number: %v", float64(e)) }
func Sqrt(x float64) (float64, error) { return math.Sqrt(math.Abs(x)), nil }`,
		// The trap the exercise warns about: a stack overflow (exit 2, not 1).
		`type ErrNegativeSqrt float64
func (e ErrNegativeSqrt) Error() string { return fmt.Sprint(e) }
func Sqrt(x float64) (float64, error) { return 0, ErrNegativeSqrt(x) }`,
	}
}

func init() {
	wrongSolutions["fibonacci"] = []string{
		// Starts at 1, 1 (a common reading of "fibonacci numbers").
		`func fibonacci() func() int {
	a, b := 1, 1
	return func() int {
		r := a
		a, b = b, a+b
		return r
	}
}`,
		// State in package variables: a second closure continues the first.
		`var a, b = 0, 1

func fibonacci() func() int {
	return func() int {
		r := a
		a, b = b, a+b
		return r
	}
}`,
		`func fibonacci() func() int { return func() int { return 0 } }`,
	}
	// Each is a whole Crawl; the prelude has Fetcher, fmt, sync and time.
	wrongSolutions["crawler"] = []string{
		// Deduplicated but sequential.
		`var seen = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

func Crawl(url string, depth int, fetcher Fetcher) {
	seen.Lock()
	if depth <= 0 || seen.m[url] {
		seen.Unlock()
		return
	}
	seen.m[url] = true
	seen.Unlock()
	_, urls, err := fetcher.Fetch(url)
	if err != nil {
		return
	}
	for _, u := range urls {
		Crawl(u, depth-1, fetcher)
	}
}`,
		// Parallel but fetches the same URLs again.
		`func Crawl(url string, depth int, fetcher Fetcher) {
	if depth <= 0 {
		return
	}
	_, urls, err := fetcher.Fetch(url)
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, u := range urls {
		wg.Add(1)
		go func() { defer wg.Done(); Crawl(u, depth-1, fetcher) }()
	}
	wg.Wait()
}`,
		// Parallel and deduplicated, but returns before the crawl is done.
		`var seen sync.Map

func Crawl(url string, depth int, fetcher Fetcher) {
	if _, dup := seen.LoadOrStore(url, true); depth <= 0 || dup {
		return
	}
	_, urls, err := fetcher.Fetch(url)
	if err != nil {
		return
	}
	for _, u := range urls {
		go Crawl(u, depth-1, fetcher)
	}
}`,
		// Parallel, deduplicated and waits, but ignores depth.
		`var seen sync.Map

func Crawl(url string, depth int, fetcher Fetcher) {
	if _, dup := seen.LoadOrStore(url, true); dup {
		return
	}
	_, urls, err := fetcher.Fetch(url)
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, u := range urls {
		wg.Add(1)
		go func() { defer wg.Done(); Crawl(u, depth-1, fetcher) }()
	}
	wg.Wait()
}`,
		// Deadlocks waiting on an unbuffered channel nobody sends to.
		`func Crawl(url string, depth int, fetcher Fetcher) {
	fetcher.Fetch(url)
	<-make(chan bool)
}`,
	}
}

// solutionFixes patch a Tour solution before it is run with its check.
// The Tour's errors.go returns "Sqrt: negative number -2", but the
// exercise text (which the check follows) asks for
// "cannot Sqrt negative number: -2".
var solutionFixes = map[string][2]string{
	"errors": {`"Sqrt: negative number %g"`, `"cannot Sqrt negative number: %g"`},
}

// wrongPreludes are the declarations around each wrong solution.
var wrongPreludes = map[string]string{
	"slices":    "package main\n\nimport \"golang.org/x/tour/pic\"\n\n%s\n\nfunc main() { pic.Show(Pic) }\n",
	"maps":      "package main\n\nimport \"strings\"\n\nvar _ = strings.Fields\n\n%s\n\nfunc main() {}\n",
	"reader":    "package main\n\nimport \"io\"\n\nvar _ = io.EOF\n\ntype MyReader struct{}\n\n%s\n\nfunc main() {}\n",
	"images":    "package main\n\nimport (\n\t\"image\"\n\t\"image/color\"\n\n\t\"golang.org/x/tour/pic\"\n)\n\ntype Image struct{}\n\n%s\n",
	"stringers": "package main\n\nimport \"fmt\"\n\ntype IPAddr [4]byte\n\n%s\n\nfunc main() {}\n",
	"rot13":     "package main\n\nimport \"io\"\n\ntype rot13Reader struct {\n\tr io.Reader\n}\n\n%s\n\nfunc main() {}\n",
	"loops":     "package main\n\n%s\n\nfunc main() {}\n",
	"errors":    "package main\n\nimport (\n\t\"fmt\"\n\t\"math\"\n)\n\nvar _ = math.Pi\n\n%s\n\nfunc main() {}\n",
	"fibonacci": "package main\n\n%s\n\nfunc main() {}\n",
	"crawler":   "package main\n\nimport (\n\t\"fmt\"\n\t\"sync\"\n)\n\nvar _ = fmt.Sprint\nvar _ sync.Mutex\n\ntype Fetcher interface {\n\tFetch(url string) (body string, urls []string, err error)\n}\n\n%s\n\nfunc main() {}\n",
	"trees":     "package main\n\nimport \"golang.org/x/tour/tree\"\n\n%s\n\nfunc main() {}\n",
}

// runWithCheck builds and runs prog with the check file next to it, as
// the editor sends them to the playground. It returns the output and
// whether the program built.
func runWithCheck(t *testing.T, name, prog, check string) (out string, exit int, built bool) {
	t.Helper()
	dir, err := os.MkdirTemp("testdata", "check-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.WriteFile(filepath.Join(dir, "prog.go"), []byte(prog), 0o644)
	os.WriteFile(filepath.Join(dir, "tourcheck.go"), []byte(check), 0o644)
	bin := filepath.Join(dir, "prog")
	build := exec.Command("go", "build", "-tags=OMIT", "-o", bin, "./"+dir)
	if b, err := build.CombinedOutput(); err != nil {
		return string(b), -1, false
	}
	cmd := exec.Command(bin)
	b, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		exit = ee.ExitCode()
	default:
		t.Fatalf("%s: %v", name, err)
	}
	return string(b), exit, true
}

func TestChecks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not available")
	}
	files, _ := filepath.Glob(filepath.Join("../../..", ChecksDir, "*.go"))
	if len(files) != len(checks) {
		t.Fatalf("%d check files, %d checks in overrides.go", len(files), len(checks))
	}
	stubs := map[string]string{}
	for file, name := range checks {
		stubs[name] = file
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".go")
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		check := string(b)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !strings.Contains(check, "\n// Needs: ") {
				t.Error("no // Needs: line (the editor shows it when the program doesn't build)")
			}
			sol, err := os.ReadFile(filepath.Join(SolutionDir[len("analysis/internal/gencontent/"):], name+".go"))
			if err != nil {
				t.Fatal(err)
			}
			if f, ok := solutionFixes[name]; ok {
				if !strings.Contains(string(sol), f[0]) {
					t.Fatalf("solution fix %q no longer applies", f[0])
				}
				sol = []byte(strings.Replace(string(sol), f[0], f[1], 1))
			}
			out, exit, built := runWithCheck(t, name, string(sol), check)
			if !built || exit != 0 || strings.Contains(out, "FAIL") || !strings.Contains(out, "ok ") {
				t.Errorf("the Tour's solution fails the check (built %v, exit %d):\n%s", built, exit, out)
			}
			if name == "slices" || name == "images" {
				if !strings.Contains(out, "IMAGE:") {
					t.Errorf("the picture is not shown:\n%.300s", out)
				}
			}

			stub, err := os.ReadFile(filepath.Join("../../..", CodeDir, stubs[name]))
			if err != nil {
				t.Fatal(err)
			}
			out, exit, built = runWithCheck(t, name, string(stub), check)
			if built && exit != 1 {
				t.Errorf("the exercise as given passes the check (exit %d):\n%s", exit, out)
			}

			for i, w := range wrongSolutions[name] {
				prog := strings.Replace(wrongPreludes[name], "%s", w, 1)
				out, exit, built := runWithCheck(t, name, prog, check)
				if !built {
					t.Errorf("wrong solution %d doesn't build:\n%s", i, out)
				} else if exit == 0 || (exit == 1 && !strings.Contains(out, "FAIL")) {
					t.Errorf("wrong solution %d passes (exit %d):\n%s", i, exit, out)
				}
			}
		})
	}
}
