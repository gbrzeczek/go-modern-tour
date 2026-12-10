// Package lsplite is a small, single-file Go language server designed to run
// as WebAssembly inside a browser Web Worker. It speaks JSON-RPC 2.0 / LSP
// messages as strings, so the transport (postMessage, stdio, tests) is pluggable.
package lsplite

import (
	"encoding/json"
	"go/format"
	"go/types"

	"go-modernized-tour/analysis/docindex"
	"go-modernized-tour/analysis/importindex"
)

// Server holds the open documents. It is not safe for concurrent use; the
// worker processes one message at a time.
type Server struct {
	docs      map[string]string
	analyses  map[string]*Analysis         // latest check of each open document
	imp       *Importer                    // nil until type data is loaded
	index     *importindex.Index           // auto-import index, nil until loaded
	pkgDocs   map[string]*docindex.Package // docs by package path, loaded on demand (DocsNeeded)
	docsAsked map[string]bool
	notify    func(msg string) // server -> client messages
	snippets  bool             // the client supports snippet completions
}

func New(notify func(msg string)) *Server {
	return &Server{docs: map[string]string{}, analyses: map[string]*Analysis{}, notify: notify,
		pkgDocs: map[string]*docindex.Package{}, docsAsked: map[string]bool{}}
}

// SetTypeData installs the type-data archive (see package typedata) and
// re-checks open documents. Until it is called only syntax is checked.
func (s *Server) SetTypeData(archive []byte) error {
	imp, err := NewImporter(archive)
	if err != nil {
		return err
	}
	s.imp = imp
	for uri := range s.docs {
		s.publishDiagnostics(uri)
	}
	return nil
}

func (s *Server) importer() types.Importer {
	if s.imp == nil {
		return nil
	}
	return s.imp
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
		var p struct {
			Capabilities struct {
				TextDocument struct {
					Completion struct {
						CompletionItem struct {
							SnippetSupport bool `json:"snippetSupport"`
						} `json:"completionItem"`
					} `json:"completion"`
				} `json:"textDocument"`
			} `json:"capabilities"`
		}
		json.Unmarshal(req.Params, &p)
		s.snippets = p.Capabilities.TextDocument.Completion.CompletionItem.SnippetSupport
		return s.reply(req.ID, map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync":           1, // full document sync
				"documentFormattingProvider": true,
				"codeActionProvider":         map[string]any{"codeActionKinds": []string{"quickfix"}},
				"completionProvider":         map[string]any{"triggerCharacters": []string{"."}},
				"signatureHelpProvider":      map[string]any{"triggerCharacters": []string{"(", ","}},
				"hoverProvider":              true,
				"renameProvider":             map[string]any{"prepareProvider": true},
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
		delete(s.analyses, p.TextDocument.URI)
		return ""
	case "textDocument/codeAction":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Range        Range            `json:"range"`
		}
		json.Unmarshal(req.Params, &p)
		return s.reply(req.ID, s.codeActions(p.TextDocument.URI, p.Range), nil)
	case "textDocument/completion":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Position     Position         `json:"position"`
		}
		json.Unmarshal(req.Params, &p)
		return s.reply(req.ID, s.complete(p.TextDocument.URI, p.Position), nil)
	case "textDocument/hover":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Position     Position         `json:"position"`
		}
		json.Unmarshal(req.Params, &p)
		return s.reply(req.ID, s.hover(p.TextDocument.URI, p.Position), nil)
	case "textDocument/prepareRename":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Position     Position         `json:"position"`
		}
		json.Unmarshal(req.Params, &p)
		result, err := s.prepareRename(p.TextDocument.URI, p.Position)
		return s.reply(req.ID, result, err)
	case "textDocument/rename":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Position     Position         `json:"position"`
			NewName      string           `json:"newName"`
		}
		json.Unmarshal(req.Params, &p)
		result, err := s.rename(p.TextDocument.URI, p.Position, p.NewName)
		return s.reply(req.ID, result, err)
	case "textDocument/signatureHelp":
		var p struct {
			TextDocument textDocumentItem `json:"textDocument"`
			Position     Position         `json:"position"`
		}
		json.Unmarshal(req.Params, &p)
		return s.reply(req.ID, s.signatureHelp(p.TextDocument.URI, p.Position), nil)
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
	Data     any    `json:"data,omitempty"`
}

// Diagnose returns syntax errors for src (no type checking).
func Diagnose(src string) []Diagnostic { return Check(src, nil).Diagnostics }

func (s *Server) publishDiagnostics(uri string) {
	a := Check(s.docs[uri], s.importer())
	s.addImportFixes(a)
	s.analyses[uri] = a
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/publishDiagnostics",
		"params":  map[string]any{"uri": uri, "diagnostics": a.Diagnostics},
	})
	s.notify(string(b))
}

// codeActions returns the quick fixes of diagnostics that overlap r.
func (s *Server) codeActions(uri string, r Range) []any {
	actions := []any{}
	a := s.analyses[uri]
	if a == nil {
		return actions
	}
	for _, d := range a.Diagnostics {
		data, ok := d.Data.(*diagnosticData)
		if !ok || before(d.Range.End, r.Start) || before(r.End, d.Range.Start) {
			continue
		}
		for _, f := range data.Fixes {
			actions = append(actions, map[string]any{
				"title":       f.Title,
				"kind":        "quickfix",
				"diagnostics": []Diagnostic{d},
				"edit":        map[string]any{"changes": map[string][]TextEdit{uri: f.Edits}},
			})
		}
	}
	return actions
}

func before(a, b Position) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character
}

// CompletionList is the result of textDocument/completion.
type CompletionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

type CompletionItem struct {
	Label               string         `json:"label"`
	Kind                int            `json:"kind,omitempty"`
	Detail              string         `json:"detail,omitempty"`
	SortText            string         `json:"sortText,omitempty"`
	InsertText          string         `json:"insertText,omitempty"`
	InsertTextFormat    int            `json:"insertTextFormat,omitempty"` // 2: snippet
	AdditionalTextEdits []TextEdit     `json:"additionalTextEdits,omitempty"`
	Documentation       *MarkupContent `json:"documentation,omitempty"`
}

const snippetFormat = 2

// complete returns completion candidates at pos (see Complete). Quality is
// measured by internal/complharness.
func (s *Server) complete(uri string, pos Position) CompletionList {
	src := s.docs[uri]
	return CompletionList{Items: Complete(src, OffsetOf(src, pos), s.importer(), s.analyses[uri], CompletionOptions{
		Snippets: s.snippets,
		Imports:  s.index,
		// Only docs already loaded (no fetch for a completion: lsp-client
		// has no completionItem/resolve, and the list must come at once).
		// DocsPrefetch loads the imported packages' files in the background.
		Docs: s.docFor,
	})}
}
