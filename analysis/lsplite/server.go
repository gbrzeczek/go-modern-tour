// Package lsplite is a small, single-file Go language server designed to run
// as WebAssembly inside a browser Web Worker. It speaks JSON-RPC 2.0 / LSP
// messages as strings, so the transport (postMessage, stdio, tests) is pluggable.
package lsplite

import (
	"encoding/json"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"unicode/utf8"
)

// Server holds the open documents. It is not safe for concurrent use; the
// worker processes one message at a time.
type Server struct {
	docs   map[string]string
	notify func(msg string) // server -> client messages
}

func New(notify func(msg string)) *Server {
	return &Server{docs: map[string]string{}, notify: notify}
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type textDocumentItem struct {
	URI  string `json:"uri"`
	Text string `json:"text"`
}

// Handle processes one incoming message and returns the response to send
// (empty for notifications).
func (s *Server) Handle(msg string) string {
	var req request
	if err := json.Unmarshal([]byte(msg), &req); err != nil {
		return s.reply(nil, nil, &rpcError{Code: -32700, Message: err.Error()})
	}
	switch req.Method {
	case "initialize":
		return s.reply(req.ID, map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync":           1, // full document sync
				"documentFormattingProvider": true,
				"positionEncoding":           "utf-16",
			},
			"serverInfo": map[string]any{"name": "lsplite", "version": "0.0.1"},
		}, nil)
	case "initialized", "$/setTrace", "$/cancelRequest":
		return ""
	case "shutdown":
		return s.reply(req.ID, nil, nil)
	case "textDocument/didOpen":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
		}
		json.Unmarshal(req.Params, &p)
		s.docs[p.TextDocument.URI] = p.TextDocument.Text
		s.publishDiagnostics(p.TextDocument.URI)
		return ""
	case "textDocument/didChange":
		var p struct {
			TextDocument   textDocumentItem `json:"textDocument"`
			ContentChanges []struct {
				Range *Range `json:"range,omitempty"`
				Text  string `json:"text"`
			} `json:"contentChanges"`
		}
		json.Unmarshal(req.Params, &p)
		uri := p.TextDocument.URI
		for _, c := range p.ContentChanges {
			if c.Range == nil {
				s.docs[uri] = c.Text
			} else {
				src := s.docs[uri]
				start := OffsetOf(src, c.Range.Start)
				end := OffsetOf(src, c.Range.End)
				s.docs[uri] = src[:start] + c.Text + src[end:]
			}
		}
		s.publishDiagnostics(uri)
		return ""
	case "textDocument/didClose":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
		}
		json.Unmarshal(req.Params, &p)
		delete(s.docs, p.TextDocument.URI)
		return ""
	case "textDocument/formatting":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
		}
		json.Unmarshal(req.Params, &p)
		src := s.docs[p.TextDocument.URI]
		out, err := format.Source([]byte(src))
		if err != nil || string(out) == src {
			return s.reply(req.ID, []any{}, nil)
		}
		return s.reply(req.ID, []map[string]any{{
			"range":   Range{Start: Position{}, End: PositionOf(src, len(src))},
			"newText": string(out),
		}}, nil)
	default:
		if req.ID == nil {
			return "" // unknown notification: ignore
		}
		return s.reply(req.ID, nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}

func (s *Server) reply(id json.RawMessage, result any, err *rpcError) string {
	if id == nil {
		id = json.RawMessage("null")
	}
	b, _ := json.Marshal(response{JSONRPC: "2.0", ID: id, Result: result, Error: err})
	return string(b)
}

type Diagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

// Diagnose returns syntax errors for src. Type errors come next, once stdlib
// export data is bundled (see README roadmap).
func Diagnose(src string) []Diagnostic {
	diags := []Diagnostic{}
	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, "main.go", src, parser.AllErrors|parser.SkipObjectResolution)
	if list, ok := err.(scanner.ErrorList); ok {
		for _, e := range list {
			start, end := e.Pos.Offset, e.Pos.Offset
			// Underline one character where possible so the error is visible.
			if end < len(src) && src[end] != '\n' {
				_, size := utf8.DecodeRuneInString(src[end:])
				end += size
			}
			diags = append(diags, Diagnostic{
				Range:    Range{Start: PositionOf(src, start), End: PositionOf(src, end)},
				Severity: 1,
				Source:   "syntax",
				Message:  e.Msg,
			})
		}
	}
	return diags
}

func (s *Server) publishDiagnostics(uri string) {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/publishDiagnostics",
		"params":  map[string]any{"uri": uri, "diagnostics": Diagnose(s.docs[uri])},
	})
	s.notify(string(b))
}
