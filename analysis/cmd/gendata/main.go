// Command gendata writes the type-data archive used by the in-browser
// language server. It must run with the same Go toolchain as the WASM build,
// because the export data format follows the go/types version.
//
//	go run ./cmd/gendata -o ../web/src/lsp/typedata.bin
package main

import (
	"flag"
	"log"
	"os"

	"go-modernized-tour/analysis/internal/gendata"
)

func main() {
	out := flag.String("o", "typedata.bin", "output file")
	flag.Parse()
	data, err := gendata.Generate(".", gendata.Packages)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s: %d bytes", *out, len(data))
}
