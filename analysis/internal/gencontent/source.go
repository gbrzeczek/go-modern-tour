// Package gencontent converts the Tour of Go's present-format sources
// (golang.org/x/website, _content/tour; BSD-3-Clause, © The Go Authors)
// into the lesson JSON and programs the web app loads. See docs/PLAN.md,
// phase 6.
package gencontent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Module and Version pin the Tour sources. Changing Version changes the
// lessons, hence the completion corpus: run `make content baseline floor`.
const (
	Module  = "golang.org/x/website"
	Version = "v0.0.0-20261209181913-f9a3e6f09829"
	TourDir = "_content/tour"
)

// Download fetches the pinned x/website module into the module cache (the
// go command verifies it against the checksum database) and returns the
// module's directory. x/website needs a newer Go than this module, so it
// can't be a requirement in go.mod; the download runs outside any module.
func Download() (string, error) {
	cmd := exec.Command("go", "mod", "download", "-json", Module+"@"+Version)
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GO111MODULE=on")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var info struct{ Dir, Error string }
	if jerr := json.Unmarshal(out, &info); jerr == nil && info.Error != "" {
		return "", fmt.Errorf("go mod download %s@%s: %s", Module, Version, info.Error)
	}
	if err != nil {
		return "", fmt.Errorf("go mod download %s@%s: %v\n%s", Module, Version, err, stderr.Bytes())
	}
	if info.Dir == "" {
		return "", fmt.Errorf("go mod download %s@%s: no directory in %s", Module, Version, out)
	}
	return info.Dir, nil
}

// TourPath returns the Tour content directory inside a module directory.
func TourPath(moduleDir string) string { return filepath.Join(moduleDir, filepath.FromSlash(TourDir)) }
