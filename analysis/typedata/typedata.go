// Package typedata reads and writes the type-data archive that the in-browser
// language server uses to type-check imports without the Go toolchain.
//
// The archive maps import paths to export data produced by
// golang.org/x/tools/go/gcexportdata. Each entry is self-contained ("deep"),
// so a package can be decoded on its first import without touching the rest.
//
// Layout (all integers are unsigned varints):
//
//	magic "GMTD" | version | count | count × (pathLen path dataLen data)
package typedata

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
)

const (
	magic   = "GMTD"
	version = 1
)

// Write encodes pkgs (import path -> export data) in a deterministic order.
func Write(w io.Writer, pkgs map[string][]byte) error {
	paths := make([]string, 0, len(pkgs))
	for p := range pkgs {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var buf bytes.Buffer
	buf.WriteString(magic)
	putUvarint(&buf, version)
	putUvarint(&buf, uint64(len(paths)))
	for _, p := range paths {
		putUvarint(&buf, uint64(len(p)))
		buf.WriteString(p)
		putUvarint(&buf, uint64(len(pkgs[p])))
		buf.Write(pkgs[p])
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// Read decodes an archive. The returned slices alias data.
func Read(data []byte) (map[string][]byte, error) {
	if !bytes.HasPrefix(data, []byte(magic)) {
		return nil, errors.New("typedata: bad magic")
	}
	r := reader{b: data[len(magic):]}
	if v := r.uvarint(); v != version {
		return nil, fmt.Errorf("typedata: unsupported version %d", v)
	}
	n := r.uvarint()
	pkgs := make(map[string][]byte, n)
	for i := uint64(0); i < n && r.err == nil; i++ {
		path := string(r.bytes(r.uvarint()))
		pkgs[path] = r.bytes(r.uvarint())
	}
	if r.err != nil {
		return nil, r.err
	}
	return pkgs, nil
}

func putUvarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	buf.Write(tmp[:binary.PutUvarint(tmp[:], v)])
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) uvarint() uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.err = errors.New("typedata: truncated archive")
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) bytes(n uint64) []byte {
	if r.err != nil {
		return nil
	}
	if n > uint64(len(r.b)) {
		r.err = errors.New("typedata: truncated archive")
		return nil
	}
	out := r.b[:n:n]
	r.b = r.b[n:]
	return out
}
