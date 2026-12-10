package complharness

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-modernized-tour/analysis/lsplite"
)

// GoplsSettings are sent as initializationOptions. completionBudget 0 turns
// off gopls's time limit on deep completion, so results do not depend on
// machine speed. completeUnimported is off because its candidates depend on
// the contents of the local module cache; every expected identifier in the
// corpus is reachable through the file's own imports.
var GoplsSettings = map[string]any{
	"completionBudget":   "0s",
	"completeUnimported": false,
	"usePlaceholders":    false,
}

// GoplsUnimportedSettings are used for the unimported kinds only, by a
// second gopls process. Members of standard library packages then come from
// gopls's built-in symbol table, which doesn't depend on the machine;
// x/tour members and package names may come from the module cache, which
// the temporary module fills with golang.org/x/tour only.
var GoplsUnimportedSettings = map[string]any{
	"completionBudget":   "0s",
	"completeUnimported": true,
	"usePlaceholders":    false,
}

// Gopls drives a gopls process over stdio JSON-RPC. The edited program lives
// in a temporary module that requires golang.org/x/tour, so Tour programs
// type-check as they do on the Playground.
type Gopls struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	dir     string
	uri     string
	version int
	id      int
	timeout time.Duration

	mu      sync.Mutex
	pending map[int]chan rpcMsg
	dead    chan struct{}
	stderr  strings.Builder
}

type rpcMsg struct {
	ID     *json.RawMessage `json:"id,omitempty"`
	Method string           `json:"method,omitempty"`
	Result json.RawMessage  `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// GoplsVersion returns the first line of `gopls version`.
func GoplsVersion(path string) (string, error) {
	out, err := exec.Command(path, "version").Output()
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line), err
}

// StartGopls starts gopls (path to the binary) in a fresh temporary module.
// goSum is the content of the go.sum to use (the analysis module's, which
// covers golang.org/x/tour).
func StartGopls(path string, goSum []byte, settings map[string]any) (*Gopls, error) {
	dir, err := os.MkdirTemp("", "complharness-")
	if err != nil {
		return nil, err
	}
	gomod := "module tourcheck\n\ngo 1.24\n\nrequire golang.org/x/tour v0.1.0\n"
	files := map[string]string{"go.mod": gomod, "go.sum": string(goSum), "main.go": "package main\n\nfunc main() {}\n"}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	g := &Gopls{dir: dir, uri: "file://" + filepath.ToSlash(filepath.Join(dir, "main.go")),
		pending: map[int]chan rpcMsg{}, dead: make(chan struct{}), timeout: 60 * time.Second}
	g.cmd = exec.Command(path)
	g.cmd.Dir = dir
	g.cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-mod=mod")
	g.cmd.Stderr = &g.stderr
	if g.stdin, err = g.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := g.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := g.cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	go g.readLoop(bufio.NewReader(stdout))

	_, err = g.call("initialize", map[string]any{
		"processId":             os.Getpid(),
		"rootUri":               "file://" + filepath.ToSlash(dir),
		"workspaceFolders":      []map[string]any{{"uri": "file://" + filepath.ToSlash(dir), "name": "tourcheck"}},
		"initializationOptions": settings,
		"capabilities":          clientCapabilities,
	})
	if err != nil {
		g.Close()
		return nil, err
	}
	g.notify("initialized", map[string]any{})
	g.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": g.uri, "languageId": "go", "version": 0, "text": files["main.go"]},
	})
	return g, nil
}

func (g *Gopls) readLoop(r *bufio.Reader) {
	defer close(g.dead)
	for {
		length := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
				length, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		if length < 0 {
			return
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var m rpcMsg
		if json.Unmarshal(body, &m) != nil || m.ID == nil {
			continue // notification (diagnostics, logs)
		}
		if m.Method != "" {
			// A request from the server (configuration, progress, registration):
			// accept it with an empty result.
			g.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
			continue
		}
		id, _ := strconv.Atoi(string(*m.ID))
		g.mu.Lock()
		ch := g.pending[id]
		delete(g.pending, id)
		g.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

func (g *Gopls) write(msg any) error {
	b, _ := json.Marshal(msg)
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := fmt.Fprintf(g.stdin, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

func (g *Gopls) notify(method string, params any) error {
	return g.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (g *Gopls) call(method string, params any) (json.RawMessage, error) {
	g.mu.Lock()
	g.id++
	id := g.id
	ch := make(chan rpcMsg, 1)
	g.pending[id] = ch
	g.mu.Unlock()
	if err := g.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, crashError{"gopls: " + err.Error()}
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		return m.Result, nil
	case <-g.dead:
		return nil, crashError{"gopls exited: " + lastLines(g.stderr.String(), 5)}
	case <-time.After(g.timeout):
		return nil, fmt.Errorf("%s: timed out after %v", method, g.timeout)
	}
}

func (g *Gopls) Complete(text string, pos lsplite.Position) ([]Item, error) {
	g.version++
	err := g.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": g.uri, "version": g.version},
		"contentChanges": []map[string]any{{"text": text}},
	})
	if err != nil {
		return nil, crashError{"gopls: " + err.Error()}
	}
	res, err := g.call("textDocument/completion", completionParams(g.uri, pos))
	if err != nil {
		return nil, err
	}
	return parseCompletion(res)
}

// Close shuts gopls down and removes its module.
func (g *Gopls) Close() error {
	done := make(chan struct{})
	go func() {
		g.call("shutdown", nil)
		g.notify("exit", nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	g.stdin.Close()
	select {
	case <-g.dead:
	case <-time.After(5 * time.Second):
		g.cmd.Process.Kill()
	}
	g.cmd.Wait()
	return os.RemoveAll(g.dir)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
