package lsplite

import (
	"bytes"
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/gcexportdata"

	"go-modernized-tour/analysis/typedata"
)

// Importer resolves imports from a type-data archive. Each package is decoded
// on its first import and cached; all packages share one map so that types
// common to several entries keep a single identity.
type Importer struct {
	fset *token.FileSet
	data map[string][]byte
	pkgs map[string]*types.Package
}

// NewImporter decodes the archive's index (not the packages themselves).
func NewImporter(archive []byte) (*Importer, error) {
	data, err := typedata.Read(archive)
	if err != nil {
		return nil, err
	}
	return &Importer{fset: token.NewFileSet(), data: data, pkgs: map[string]*types.Package{}}, nil
}

// Has reports whether path is importable.
func (imp *Importer) Has(path string) bool {
	_, ok := imp.data[path]
	return ok || path == "unsafe"
}

func (imp *Importer) Import(path string) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	if p := imp.pkgs[path]; p != nil && p.Complete() {
		return p, nil
	}
	d, ok := imp.data[path]
	if !ok {
		return nil, fmt.Errorf("package %s is not available in the tour", path)
	}
	// A package may already be in pkgs, partially filled in from another
	// entry; the decoder adds the missing objects and marks it complete.
	return gcexportdata.Read(bytes.NewReader(d), imp.fset, imp.pkgs, path)
}
