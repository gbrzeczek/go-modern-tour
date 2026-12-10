// Package importindex is the auto-import index: for every package a Tour
// program may import, its name, how common it is, and its exported symbols.
// It is generated at build time (internal/gendata) and shipped next to the
// WASM as JSON (web/src/lsp/imports.json), loaded after the type data.
//
// The server uses it to complete pkg.Name when pkg is not imported yet, and
// to offer the import as a quick fix for "undefined: pkg". It needs no type
// information, so nothing is decoded until the import is added.
package importindex

import (
	"encoding/json"
	"fmt"
	"go/types"
	"sort"
)

// Version changes when the format does.
const Version = 1

type Index struct {
	Version  int        `json:"version"`
	Packages []*Package `json:"packages"`

	byName map[string][]*Package // most common first
}

type Package struct {
	Path string `json:"path"`
	Name string `json:"name"`
	// Uses counts the Go files of the toolchain's own source tree (tests
	// included; cmd, runtime and internal packages left out) that import
	// the package: a measure of how common it is in ordinary code, used to
	// rank packages that share a name (math/rand before crypto/rand).
	Uses int `json:"uses"`
	// Symbols are the exported members, sorted by name, each encoded as
	// "<kind><name>" (see Symbol). Completion decodes the package from the
	// type data for types; the names tell which package has a member
	// without decoding every candidate.
	Symbols []string `json:"symbols"`
}

// Symbol kinds, the first byte of an encoded symbol.
const (
	Func      = 'f' // a function with parameters
	FuncNoArg = 'F' // a function without parameters
	Var       = 'v'
	Const     = 'c'
	Type      = 't' // a type other than the two below
	Struct    = 's'
	Interface = 'i'
)

// Symbol is a decoded symbol.
type Symbol struct {
	Kind byte
	Name string
}

func (p *Package) Symbol(i int) Symbol {
	return Symbol{Kind: p.Symbols[i][0], Name: p.Symbols[i][1:]}
}

// Has reports whether the package has an exported member name.
func (p *Package) Has(name string) bool {
	i := sort.Search(len(p.Symbols), func(i int) bool { return p.Symbols[i][1:] >= name })
	return i < len(p.Symbols) && p.Symbols[i][1:] == name
}

// Read decodes an index.
func Read(data []byte) (*Index, error) {
	var ix Index
	if err := json.Unmarshal(data, &ix); err != nil {
		return nil, fmt.Errorf("importindex: %v", err)
	}
	if ix.Version != Version {
		return nil, fmt.Errorf("importindex: unsupported version %d", ix.Version)
	}
	ix.byName = map[string][]*Package{}
	for _, p := range ix.Packages {
		ix.byName[p.Name] = append(ix.byName[p.Name], p)
	}
	for _, ps := range ix.byName {
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].Uses > ps[j].Uses })
	}
	return &ix, nil
}

// ByName returns the packages named name, most common first.
func (ix *Index) ByName(name string) []*Package {
	if ix == nil {
		return nil
	}
	return ix.byName[name]
}

// Uses returns the largest Uses count of all packages (for normalizing).
func (ix *Index) MaxUses() int {
	m := 1
	for _, p := range ix.Packages {
		m = max(m, p.Uses)
	}
	return m
}

// Build makes the index entry of a type-checked package.
func Build(pkg *types.Package, uses int) *Package {
	p := &Package{Path: pkg.Path(), Name: pkg.Name(), Uses: uses, Symbols: []string{}}
	scope := pkg.Scope()
	for _, name := range scope.Names() { // sorted
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		var kind byte
		switch obj := obj.(type) {
		case *types.Func:
			kind = Func
			if obj.Signature().Params().Len() == 0 {
				kind = FuncNoArg
			}
		case *types.Var:
			kind = Var
		case *types.Const:
			kind = Const
		case *types.TypeName:
			kind = Type
			switch obj.Type().Underlying().(type) {
			case *types.Struct:
				kind = Struct
			case *types.Interface:
				kind = Interface
			}
		default:
			continue
		}
		p.Symbols = append(p.Symbols, string(kind)+name)
	}
	return p
}

// Write encodes an index (packages sorted by path).
func Write(pkgs []*Package) ([]byte, error) {
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].Path < pkgs[j].Path })
	return json.Marshal(Index{Version: Version, Packages: pkgs})
}
