// Command complharness measures completion quality of lsplite against gopls.
//
// By default it runs lsplite on the fast corpus (lesson programs and
// lsplite/testdata/valid) and compares against the recorded gopls baseline:
//
//	go run ./cmd/complharness                      # report (part of make test)
//	go run ./cmd/complharness -gopls $(which gopls)          # also run gopls live
//	go run ./cmd/complharness -gopls $(which gopls) -update  # rewrite the baseline
//	go run ./cmd/complharness -gopls $(which gopls) -tour $TOUR_DIR  # + the real Tour
//	go run ./cmd/complharness -record-floor        # raise lsplite's floor after an improvement
//
// Use gopls v0.20.0 (the newest release that builds with Go 1.24); the
// baseline records its version.
//
// Run it from the analysis module directory. It exits non-zero if the
// baseline is stale, lsplite crashes, or lsplite scores below its recorded
// floor (testdata/lsplite-floor.json) in any kind.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go-modernized-tour/analysis/internal/complharness"
	"go-modernized-tour/analysis/internal/gendata"
	"go-modernized-tour/analysis/lsplite"
)

func main() {
	root := flag.String("root", ".", "analysis module directory")
	typedataPath := flag.String("typedata", "../web/src/lsp/typedata.bin", "type-data archive (generated if missing)")
	flag.StringVar(&importsPath, "imports", "../web/src/lsp/imports.json", "auto-import index (generated with the type data if missing)")
	baselinePath := flag.String("baseline", "internal/complharness/testdata/gopls-baseline.json", "gopls baseline file")
	goplsPath := flag.String("gopls", "", "gopls binary: run gopls live instead of reading the baseline")
	update := flag.Bool("update", false, "rewrite the baseline from a live gopls run (needs -gopls)")
	tourDir := flag.String("tour", os.Getenv("TOUR_DIR"), "also use every program of the real Tour under this directory (needs -gopls for gopls numbers)")
	strict := flag.Bool("strict", false, "with -gopls: fail if live gopls ranks any case differently from the baseline")
	verbose := flag.Bool("v", false, "list every case with the rank of the expected identifier")
	flag.StringVar(&floorPath, "floor", "internal/complharness/testdata/lsplite-floor.json", "lsplite's recorded scores (fast corpus)")
	flag.BoolVar(&recordFloor, "record-floor", false, "rewrite the floor from this run (fast corpus only)")
	flag.Parse()
	if err := run(*root, *typedataPath, *baselinePath, *goplsPath, *tourDir, *update, *strict, *verbose); err != nil {
		fmt.Fprintln(os.Stderr, "complharness:", err)
		os.Exit(1)
	}
}

var (
	floorPath   string
	importsPath string
	recordFloor bool
)

func run(root, typedataPath, baselinePath, goplsPath, tourDir string, update, strict, verbose bool) error {
	t0 := time.Now()
	if update && (goplsPath == "" || tourDir != "") {
		return fmt.Errorf("-update needs -gopls and covers only the fast corpus (no -tour)")
	}
	archive, err := os.ReadFile(under(root, typedataPath))
	index, err2 := os.ReadFile(under(root, importsPath))
	if err != nil || err2 != nil {
		if archive, index, err = gendata.GenerateWithIndex(root, gendata.Packages); err != nil {
			return err
		}
	}
	imp, err := lsplite.NewImporter(archive)
	if err != nil {
		return err
	}
	progs, err := complharness.Corpus(root)
	if err != nil {
		return err
	}
	fast := complharness.GenerateAll(progs, imp)
	cases := fast
	if tourDir != "" {
		tour, err := complharness.TourCorpus(tourDir)
		if err != nil {
			return err
		}
		progs = append(progs, tour...)
		cases = append(cases, complharness.GenerateAll(tour, imp)...)
	}

	results := map[string][]complharness.Result{}
	timed := map[string]bool{"lsplite": true}
	names := []string{"gopls", "lsplite"}
	baseline, baseErr := complharness.LoadBaseline(under(root, baselinePath))
	if baseErr == nil {
		baseErr = baseline.Matches(fast)
	}

	var goplsVersion string
	if goplsPath != "" {
		goplsVersion, _ = complharness.GoplsVersion(goplsPath)
		goSum, err := os.ReadFile(filepath.Join(root, "go.sum"))
		if err != nil {
			return err
		}
		g, err := complharness.StartGopls(goplsPath, goSum, complharness.GoplsSettings)
		if err != nil {
			return fmt.Errorf("starting gopls: %v", err)
		}
		gu, err := complharness.StartGopls(goplsPath, goSum, complharness.GoplsUnimportedSettings)
		if err != nil {
			return fmt.Errorf("starting gopls: %v", err)
		}
		results["gopls"] = complharness.RunSplit(g, gu, cases)
		g.Close()
		gu.Close()
		timed["gopls"] = true
	} else if baseErr != nil {
		return baseErr
	} else {
		goplsVersion = baseline.Gopls + " (baseline)"
		results["gopls"] = baseline.Results
	}

	l, err := complharness.NewLsplite(archive, index)
	if err != nil {
		return err
	}
	results["lsplite"] = complharness.Run(l, cases)

	fmt.Printf("Completion harness: %d programs, %d cases; oracle %s\n", len(progs), len(cases), goplsVersion)
	if tourDir != "" && goplsPath == "" {
		names = []string{"lsplite"} // the baseline covers only the fast corpus
	}
	complharness.Report(os.Stdout, names, results, timed)
	if !timed["gopls"] && tourDir == "" {
		t := baseline.Timing["all"]
		fmt.Printf("gopls times as recorded in the baseline: p50 %.1fms, p95 %.1fms\n", t[0], t[1])
	}
	if verbose {
		for i, c := range cases {
			g, l := complharness.Result{Rank: -1}, results["lsplite"][i]
			if i < len(results["gopls"]) { // the baseline covers only the fast corpus
				g = results["gopls"][i]
			}
			fmt.Printf("%-60s %-14s gopls=%-3d lsplite=%-3d gopls:%q lsplite:%q\n", c.ID(), c.Expected,
				g.Rank, l.Rank, g.Top, l.Top)
		}
	}

	if goplsPath != "" && tourDir == "" {
		if update {
			if err := complharness.NewBaseline(goplsVersion, results["gopls"]).Save(under(root, baselinePath)); err != nil {
				return err
			}
			fmt.Println("wrote", baselinePath)
			baseErr = nil
		} else if baseErr == nil {
			diff, skipped := 0, 0
			for i, r := range results["gopls"] {
				if cases[i].Kind == complharness.KindUnimportedPkg {
					// gopls finds unimported package names by scanning
					// GOROOT and the module cache in the background; which
					// ones it has found when it answers varies by run.
					skipped++
					continue
				}
				if r.Rank != baseline.Results[i].Rank {
					diff++
				}
			}
			fmt.Printf("live gopls vs baseline: %d of %d cases rank the expected identifier differently (%d %s cases not compared)\n",
				diff, len(cases)-skipped, skipped, complharness.KindUnimportedPkg)
			if strict && diff > 0 {
				baseErr = fmt.Errorf("gopls results differ from the baseline; rerun with -v to see them, or `make baseline` to rewrite it")
			}
		}
	}
	if tourDir == "" && !update { // after -update, `make floor` follows
		path := under(root, floorPath)
		if recordFloor {
			if err := complharness.NewFloor(results["lsplite"]).Save(path); err != nil {
				return err
			}
			fmt.Println("wrote", floorPath)
		} else if floor, err := complharness.LoadFloor(path); err != nil {
			return fmt.Errorf("%v (run `make floor` to record it)", err)
		} else {
			better, err := floor.Check(results["lsplite"][:len(fast)])
			if err != nil {
				return err
			}
			if len(better) > 0 {
				fmt.Printf("lsplite is above its floor (run `make floor` to raise it):\n  %s\n", strings.Join(better, "\n  "))
			}
		}
	}
	fmt.Printf("took %v\n", time.Since(t0).Round(time.Millisecond))

	if s := complharness.Summarize(results["lsplite"]); s.Crashes > 0 {
		return fmt.Errorf("lsplite crashed on %d cases", s.Crashes)
	}
	if s := complharness.Summarize(results["gopls"]); s.Crashes > 0 {
		return fmt.Errorf("gopls crashed on %d cases", s.Crashes)
	}
	return baseErr
}

// under resolves a path flag relative to the module root unless it is
// absolute.
func under(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}
