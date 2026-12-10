# Go Modernized Tour

An interactive Go tutorial in the spirit of *A Tour of Go*, with a real editor:
syntax highlighting, language-server features (diagnostics, formatting, and
soon completion, hover, rename, auto-import), vim mode, keyboard shortcuts and
color schemes. Language intelligence runs **entirely in the browser**, as Go
compiled to WebAssembly.

## Architecture

```
┌──────────── Main thread ─────────────┐    ┌──── Web Worker: analysis.wasm ─────┐
│ SolidJS shell + lessons              │    │ lsplite: single-file Go LSP        │
│ CodeMirror 6                         │◄──►│ go/parser, go/types, go/format     │
│  ├ @codemirror/lang-go (Lezer)       │LSP │ (stdlib export data: TODO)         │
│  ├ @replit/codemirror-vim, themes    │JSON└────────────────────────────────────┘
│  └ @codemirror/lsp-client ─ postMessage
│ Run ─► /api/compile (Go Playground backend)
└──────────────────────────────────────┘
```

| Path | What |
|---|---|
| `analysis/lsplite` | The language server (pure Go, unit-tested natively) |
| `analysis/cmd/analysis` | WASM entry point exposing `lspliteSend` / `lspliteOnNotify` |
| `web/src/lsp` | Worker that hosts the WASM + postMessage transport for the LSP client |
| `web/src/editor` | CodeMirror setup, keymaps, vim ex commands, themes |
| `web/src/runner.ts` | Runs code on the Go Playground backend |
| `web/src/content` | Lessons (placeholders for now) |

## Development

Requirements: Go 1.24+, Node 22+.

```bash
make setup   # npm ci + build the WASM language server
make dev     # http://localhost:5173 (rebuilds WASM first)
make test    # go vet + go test + TS typecheck
make build   # production bundle in web/dist
```

After changing Go code in `analysis/`, re-run `make wasm` and reload the page.

The dev server proxies `/api/compile` to `play.golang.org`. For production,
self-host [golang/playground](https://github.com/golang/playground) or a small
proxy at the same path.

## Shortcuts

| Keys | Action | Vim ex |
|---|---|---|
| `Ctrl/⌘-Enter` | Run | `:run` |
| `Shift-Alt-F` | Format (gofmt) | `:format` |
| `Alt-→` / `Alt-←` | Next / previous lesson | `:next` / `:prev` |
| | Reset lesson code | `:reset` |

## Roadmap

1. **Editor MVP** (done): highlighting, vim, themes, shortcuts, syntax diagnostics, gofmt, run.
2. **Type checking**: bundle stdlib (+ `golang.org/x/tour/{pic,wc,tree,reader}`) export data; type-error diagnostics.
3. **Completion test harness**: delete code at random points in every lesson and score top-N completions, with gopls as the reference.
4. **Completion**: scope-aware, expected-type ranking, mid-edit recovery (placeholder insertion, text repair, last-good type info).
5. **Hover docs** (go/doc index keyed by objectpath), **auto-import**, **rename** with conflict checks, signature help.
6. **Content pipeline**: convert the BSD-licensed Tour of Go lessons at build time, with attribution.
7. **Offline**: service worker, Yaegi-in-WASM fallback runner, IndexedDB progress.
