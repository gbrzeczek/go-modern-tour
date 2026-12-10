// Package gencontent converts the Tour of Go's present-format sources
// (golang.org/x/website, _content/tour; BSD-3-Clause, © The Go Authors)
// into the lesson JSON and programs the web app loads. See docs/PLAN.md,
// phase 6.
package gencontent

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"
)

// Module, Version and Sum pin the Tour sources. Sum is the module's hash
// as the checksum database (sum.golang.org) records it. Changing Version
// changes the lessons, hence the completion corpus: run
// `make content baseline floor`.
const (
	Module  = "golang.org/x/website"
	Version = "v0.0.0-20261209181913-f9a3e6f09829"
	Sum     = "h1:n1BO1FJuQdkiKUihWQiqqt5W67CLew+KwzS5CjHEqfc="
	TourDir = "_content/tour"
)

// Download returns a directory holding the pinned module's LICENSE and
// _content/tour. It uses the module cache if the module is there;
// otherwise it fetches the module zip from the module proxy ($GOPROXY),
// checks it against Sum and extracts those files into the user cache
// directory. (`go mod download` would do, but x/website's go.mod needs Go
// 1.26: with GOTOOLCHAIN=local it refuses, and otherwise it downloads a
// whole toolchain to fetch a zip. For the same reason x/website can't be
// a requirement of this module.)
func Download() (string, error) {
	if dir := goEnv("GOMODCACHE"); dir != "" {
		d := filepath.Join(dir, "golang.org", "x", "website@"+Version)
		if _, err := os.Stat(filepath.Join(d, TourDir, "welcome.article")); err == nil {
			return d, nil
		}
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(cache, "go-modern-tour", "website@"+Version)
	if _, err := os.Stat(filepath.Join(dest, ".complete")); err == nil {
		return dest, nil
	}
	zipFile, err := fetchZip()
	if err != nil {
		return "", err
	}
	defer os.Remove(zipFile)
	if sum, err := dirhash.HashZip(zipFile, dirhash.Hash1); err != nil {
		return "", err
	} else if sum != Sum {
		return "", fmt.Errorf("%s@%s: zip hash %s, want %s", Module, Version, sum, Sum)
	}
	if err := os.RemoveAll(dest); err != nil {
		return "", err
	}
	if err := extract(zipFile, dest); err != nil {
		return "", err
	}
	return dest, os.WriteFile(filepath.Join(dest, ".complete"), nil, 0o644)
}

func goEnv(name string) string {
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// fetchZip downloads the module zip from the first usable $GOPROXY entry.
func fetchZip() (string, error) {
	proxies := goEnv("GOPROXY")
	if proxies == "" {
		proxies = "https://proxy.golang.org"
	}
	var lastErr error
	for _, p := range strings.FieldsFunc(proxies, func(r rune) bool { return r == ',' || r == '|' }) {
		if p == "direct" || p == "off" {
			continue
		}
		url := strings.TrimSuffix(p, "/") + "/" + Module + "/@v/" + Version + ".zip"
		f, err := get(url)
		if err == nil {
			return f, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no module proxy in GOPROXY=%q", proxies)
	}
	return "", lastErr
}

func get(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	f, err := os.CreateTemp("", "x-website-*.zip")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("GET %s: %v", url, err)
	}
	return f.Name(), nil
}

// extract writes the zip's LICENSE and _content/tour files under dest.
func extract(zipFile, dest string) error {
	z, err := zip.OpenReader(zipFile)
	if err != nil {
		return err
	}
	defer z.Close()
	prefix := Module + "@" + Version + "/"
	n := 0
	for _, f := range z.File {
		rel, ok := strings.CutPrefix(f.Name, prefix)
		if !ok || f.FileInfo().IsDir() || (rel != "LICENSE" && !strings.HasPrefix(rel, TourDir+"/")) {
			continue
		}
		if strings.Contains(rel, "..") {
			return fmt.Errorf("bad path in module zip: %s", f.Name)
		}
		out := filepath.Join(dest, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return fmt.Errorf("%s: no %s files", zipFile, TourDir)
	}
	return nil
}

// TourPath returns the Tour content directory inside a module directory.
func TourPath(moduleDir string) string { return filepath.Join(moduleDir, filepath.FromSlash(TourDir)) }
