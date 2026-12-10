// Command gendata writes the type-data archive used by the in-browser
// language server. It must run with the same Go toolchain as the WASM build,
// because the export data format follows the go/types version.
//
//	go run ./cmd/gendata -o ../web/src/lsp/typedata.bin -imports ../web/src/lsp/imports.json
package main

import (
	"flag"
	"log"
	"os"

	"go-modernized-tour/analysis/internal/gendata"
)

func main() {
	out := flag.String("o", "typedata.bin", "type-data archive (package typedata)")
	imports := flag.String("imports", "imports.json", "auto-import index (package importindex)")
	flag.Parse()
	data, index, err := gendata.GenerateWithIndex(".", gendata.Packages)
	if err != nil {
		log.Fatal(err)
	}
	for path, b := range map[string][]byte{*out: data, *imports: index} {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s: %d bytes", path, len(b))
	}
}
