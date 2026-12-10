package lsplite

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go-modernized-tour/analysis/docindex"
)

// openServer starts a server with type data and snippet support and opens
// src as file:///main.go, all through Server.Handle.
func openServer(t *testing.T, src string) *Server {
	t.Helper()
	s := New(func(string) {})
	testImporter(t) // generates the archive once
	if err := s.SetTypeData(archive); err != nil {
		t.Fatal(err)
	}
	if err := s.SetImportIndex(importIndex); err != nil {
		t.Fatal(err)
	}
	s.Handle(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"capabilities":{"textDocument":{"completion":{"completionItem":{"snippetSupport":true}}}}}}`)
	open, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen",
		"params": map[string]any{"textDocument": map[string]any{"uri": "file:///main.go", "text": src}}})
	s.Handle(string(open))
	return s
}

// cut removes the "|" cursor marker from src and returns the text and the
// marker's LSP position.
func cut(t *testing.T, src string) (string, Position) {
	t.Helper()
	cursor := strings.Index(src, "|")
	if cursor < 0 {
		t.Fatal("no cursor in source")
	}
	text := src[:cursor] + src[cursor+1:]
	return text, PositionOf(text, cursor)
}

// call sends a textDocument request at pos (with extra params merged in)
// and decodes the result into out. It returns the raw response.
func call(t *testing.T, s *Server, method string, pos Position, extra map[string]any, out any) string {
	t.Helper()
	params := map[string]any{"textDocument": map[string]any{"uri": "file:///main.go"}, "position": pos}
	for k, v := range extra {
		params[k] = v
	}
	msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	// As the worker does: load the doc file the request needs first.
	if path := s.DocsNeeded(string(msg)); path != "" {
		if d, ok := testDocs[docindex.FileName(path)]; ok {
			if err := s.SetDocs(d); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := s.Handle(string(msg))
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal([]byte(r), &resp); err != nil {
		t.Fatalf("bad response %s: %v", r, err)
	}
	if resp.Error == nil && out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			t.Fatalf("bad result %s: %v", r, err)
		}
	}
	return r
}

func posString(p Position) string { return fmt.Sprintf("%d:%d", p.Line, p.Character) }
