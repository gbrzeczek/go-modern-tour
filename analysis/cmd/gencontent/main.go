// Command gencontent converts the Tour of Go (golang.org/x/website,
// _content/tour, pinned in internal/gencontent) into the lessons the web
// app loads, and writes them into the repository (the output is
// committed; see docs/PLAN.md, phase 6). Run from the analysis directory:
//
//	go run ./cmd/gencontent          # download the pinned Tour, rewrite the content
//	go run ./cmd/gencontent -check   # fail if the committed content is out of date
//	go run ./cmd/gencontent -tour DIR  # convert a local _content/tour instead
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go-modernized-tour/analysis/internal/gencontent"
)

func main() {
	tourDir := flag.String("tour", "", "the Tour's _content/tour directory (default: download the pinned x/website)")
	root := flag.String("root", "..", "repository root")
	check := flag.Bool("check", false, "compare with the committed content instead of writing it")
	flag.Parse()

	license := ""
	if *tourDir == "" {
		dir, err := gencontent.Download()
		if err != nil {
			log.Fatal(err)
		}
		*tourDir = gencontent.TourPath(dir)
		license = filepath.Join(dir, "LICENSE")
	} else {
		license = filepath.Join(*tourDir, "..", "..", "LICENSE")
	}
	lic, err := os.ReadFile(license)
	if err != nil {
		log.Fatal(err)
	}
	checks := map[string][]byte{}
	files, _ := filepath.Glob(filepath.Join(*root, gencontent.ChecksDir, "*.go"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			log.Fatal(err)
		}
		checks[strings.TrimSuffix(filepath.Base(f), ".go")] = b
	}
	out, err := gencontent.Convert(os.DirFS(*tourDir), lic, checks)
	if err != nil {
		log.Fatal(err)
	}

	if *check {
		var diffs []string
		existing := map[string]bool{}
		for _, d := range gencontent.OwnedDirs {
			filepath.WalkDir(filepath.Join(*root, d), func(p string, e fs.DirEntry, err error) error {
				if err == nil && !e.IsDir() {
					rel, _ := filepath.Rel(*root, p)
					existing[filepath.ToSlash(rel)] = true
				}
				return nil
			})
		}
		for p, b := range out {
			old, err := os.ReadFile(filepath.Join(*root, p))
			if err != nil || !bytes.Equal(old, b) {
				diffs = append(diffs, "changed: "+p)
			}
			delete(existing, p)
		}
		for p := range existing {
			diffs = append(diffs, "stale: "+p)
		}
		if len(diffs) > 0 {
			sort.Strings(diffs)
			fmt.Fprintln(os.Stderr, strings.Join(diffs, "\n"))
			log.Fatal("generated content is out of date: run `make content`")
		}
		log.Printf("content up to date (%d files)", len(out))
		return
	}

	for _, d := range gencontent.OwnedDirs {
		if err := os.RemoveAll(filepath.Join(*root, d)); err != nil {
			log.Fatal(err)
		}
	}
	total := 0
	for p, b := range out {
		full := filepath.Join(*root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(full, b, 0o644); err != nil {
			log.Fatal(err)
		}
		total += len(b)
	}
	log.Printf("wrote %d files, %d bytes, from %s@%s", len(out), total, gencontent.Module, gencontent.Version)
}
