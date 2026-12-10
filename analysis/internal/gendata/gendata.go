// Package gendata builds the type-data archive (see package typedata) for the
// packages a Tour program may import. It runs natively at build time and in
// tests, never in the browser.
package gendata

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/tools/go/gcexportdata"
	"golang.org/x/tools/go/packages"

	"go-modernized-tour/analysis/importindex"
	"go-modernized-tour/analysis/typedata"
)

// Packages is the set of importable packages. Programs run on the Go
// Playground, so the list follows what the Tour uses plus the standard
// library packages learners commonly reach for. Dependencies of these are
// included in each entry's export data but are not importable by themselves.
var Packages = []string{
	// Used by the Tour.
	"errors", "fmt", "image", "image/color", "io", "math", "math/cmplx",
	"math/rand", "os", "runtime", "strings", "sync", "time",
	"golang.org/x/tour/pic", "golang.org/x/tour/reader",
	"golang.org/x/tour/tree", "golang.org/x/tour/wc",

	// Commonly used beyond the Tour.
	"bufio", "bytes", "cmp", "container/heap", "container/list",
	"container/ring", "context", "crypto/md5", "crypto/rand", "crypto/sha256",
	"encoding/base64", "encoding/binary", "encoding/csv", "encoding/hex",
	"encoding/json", "flag", "hash", "hash/fnv", "io/fs", "iter", "log",
	"maps", "math/big", "math/bits", "math/rand/v2", "net/http", "net/url",
	"path", "path/filepath", "reflect", "regexp", "slices", "sort",
	"strconv", "sync/atomic", "text/tabwriter", "text/template", "unicode",
	"unicode/utf8", "unsafe",
}

// Target is the platform programs are checked for: the Playground's.
var Target = []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0"}

// Generate type-checks pkgs from source and returns the encoded archive.
// dir is a directory inside a module that requires golang.org/x/tour.
func Generate(dir string, pkgs []string) ([]byte, error) {
	archive, _, err := GenerateWithIndex(dir, pkgs)
	return archive, err
}

// GenerateWithIndex returns the type-data archive and the auto-import index
// (package importindex) of pkgs.
func GenerateWithIndex(dir string, pkgs []string) (archive, index []byte, err error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports | packages.NeedDeps,
		Dir:  dir,
		Env:  append(os.Environ(), Target...),
	}
	loaded, err := packages.Load(cfg, pkgs...)
	if err != nil {
		return nil, nil, err
	}
	if n := packages.PrintErrors(loaded); n > 0 {
		return nil, nil, fmt.Errorf("gendata: %d errors loading packages", n)
	}
	uses, err := ImportCounts()
	if err != nil {
		return nil, nil, err
	}

	out := map[string][]byte{}
	var entries []*importindex.Package
	for _, p := range loaded {
		if p.Types == nil {
			return nil, nil, fmt.Errorf("gendata: no type information for %s", p.PkgPath)
		}
		entries = append(entries, importindex.Build(p.Types, uses[p.PkgPath]))
		var buf bytes.Buffer
		if p.PkgPath == "unsafe" {
			// types.Unsafe is built in; the importer handles it directly.
			continue
		}
		if err := gcexportdata.Write(&buf, token.NewFileSet(), p.Types); err != nil {
			return nil, nil, fmt.Errorf("gendata: export %s: %v", p.PkgPath, err)
		}
		out[p.PkgPath] = buf.Bytes()
	}
	var buf bytes.Buffer
	if err := typedata.Write(&buf, out); err != nil {
		return nil, nil, err
	}
	index, err = importindex.Write(entries)
	return buf.Bytes(), index, err
}

// ImportCounts counts, for every import path, the Go files of the
// toolchain's source tree ($GOROOT/src, tests included) that import it. The
// commands, the runtime and internal packages are left out: they import
// unsafe and low-level packages far more than ordinary code does. The
// counts rank packages that share a name for auto-import.
func ImportCounts() (map[string]int, error) {
	src := filepath.Join(runtime.GOROOT(), "src")
	counts := map[string]int{}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			rel, _ := filepath.Rel(src, path)
			switch {
			case d.Name() == "testdata", d.Name() == "vendor", d.Name() == "internal",
				rel == "cmd", rel == "runtime":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return nil // some files are deliberately broken
		}
		for _, is := range f.Imports {
			if p, err := strconv.Unquote(is.Path.Value); err == nil {
				counts[p]++
			}
		}
		return nil
	})
	return counts, err
}
