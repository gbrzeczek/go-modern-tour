// Command gendata writes the type-data archive used by the in-browser
// language server. It must run with the same Go toolchain as the WASM build,
// because the export data format follows the go/types version.
//
//	go run ./cmd/gendata -o ../web/src/lsp/typedata.bin -imports ../web/src/lsp/imports.json -docs ../web/src/lsp/docs
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"go-modernized-tour/analysis/internal/gendata"
)

func main() {
	out := flag.String("o", "typedata.bin", "type-data archive (package typedata)")
	imports := flag.String("imports", "imports.json", "auto-import index (package importindex)")
	docs := flag.String("docs", "docs", "directory for the doc files (package docindex); emptied first")
	flag.Parse()
	o, err := gendata.GenerateAll(".", gendata.Packages)
	if err != nil {
		log.Fatal(err)
	}
	for path, b := range map[string][]byte{*out: o.Archive, *imports: o.Imports} {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s: %d bytes", path, len(b))
	}
	if err := os.RemoveAll(*docs); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*docs, 0o755); err != nil {
		log.Fatal(err)
	}
	total := 0
	for name, b := range o.Docs {
		if err := os.WriteFile(filepath.Join(*docs, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
		total += len(b)
	}
	log.Printf("wrote %s: %d doc files, %d bytes", *docs, len(o.Docs), total)
}
