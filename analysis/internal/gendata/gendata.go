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

	"go-modernized-tour/analysis/docindex"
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
	out, err := GenerateAll(dir, pkgs)
	if err != nil {
		return nil, err
	}
	return out.Archive, nil
}

// GenerateWithIndex returns the type-data archive and the auto-import index
// (package importindex) of pkgs.
func GenerateWithIndex(dir string, pkgs []string) (archive, index []byte, err error) {
	out, err := GenerateAll(dir, pkgs)
	if err != nil {
		return nil, nil, err
	}
	return out.Archive, out.Imports, nil
}

// Output is everything generated for the browser.
type Output struct {
	Archive []byte            // type data (package typedata)
	Imports []byte            // auto-import index (package importindex)
	Docs    map[string][]byte // doc files by file name (package docindex)
}

// GenerateAll type-checks pkgs from source and returns the type data, the
// auto-import index and the docs. The docs are keyed by objectpaths of the
// very types.Package that is exported, so they agree with the decoded type
// data in the browser.
func GenerateAll(dir string, pkgs []string) (*Output, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports | packages.NeedDeps |
			packages.NeedSyntax | packages.NeedTypesInfo,
		Dir: dir,
		Env: append(os.Environ(), Target...),
	}
	loaded, err := packages.Load(cfg, pkgs...)
	if err != nil {
		return nil, err
	}
	if n := packages.PrintErrors(loaded); n > 0 {
		return nil, fmt.Errorf("gendata: %d errors loading packages", n)
	}
	uses, err := ImportCounts()
	if err != nil {
		return nil, err
	}

	result := &Output{Docs: map[string][]byte{}}
	out := map[string][]byte{}
	var entries []*importindex.Package
	addDocs := func(d *docindex.Package) error {
		b, err := docindex.Write(d)
		result.Docs[docindex.FileName(d.Path)] = b
		return err
	}
	for _, p := range loaded {
		if p.Types == nil {
			return nil, fmt.Errorf("gendata: no type information for %s", p.PkgPath)
		}
		entries = append(entries, importindex.Build(p.Types, uses[p.PkgPath]))
		if p.PkgPath == "unsafe" {
			// types.Unsafe is built in; the importer handles it directly.
			// Its docs are keyed by name, like builtin's.
			d, err := docsByName("unsafe")
			if err != nil {
				return nil, err
			}
			if err := addDocs(d); err != nil {
				return nil, err
			}
			continue
		}
		var buf bytes.Buffer
		if err := gcexportdata.Write(&buf, token.NewFileSet(), p.Types); err != nil {
			return nil, fmt.Errorf("gendata: export %s: %v", p.PkgPath, err)
		}
		out[p.PkgPath] = buf.Bytes()
		d, err := packageDocs(p)
		if err != nil {
			return nil, err
		}
		if err := addDocs(d); err != nil {
			return nil, err
		}
	}
	d, err := docsByName(docindex.Builtin)
	if err != nil {
		return nil, err
	}
	if err := addDocs(d); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := typedata.Write(&buf, out); err != nil {
		return nil, err
	}
	result.Archive = buf.Bytes()
	result.Imports, err = importindex.Write(entries)
	return result, err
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
