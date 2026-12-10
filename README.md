# Go Modernized Tour

An interactive Go tutorial in the spirit of *A Tour of Go*, with a real editor:
syntax highlighting, language-server features (diagnostics, formatting,
completion with docs and auto-import, signature help, hover docs, rename), vim mode, keyboard shortcuts and
color schemes. Language intelligence runs **entirely in the browser**, as Go
compiled to WebAssembly.

## Architecture

```
┌──────────── Main thread ─────────────┐    ┌──── Web Worker: analysis.wasm ─────┐
│ SolidJS shell + lessons              │    │ lsplite: single-file Go LSP        │
│ CodeMirror 6                         │◄──►│ go/parser, go/types, go/format     │
│  ├ @codemirror/lang-go (Lezer)       │LSP │ stdlib type data, import index     │
│  ├ @replit/codemirror-vim, themes    │JSON└────────────────────────────────────┘
│  └ @codemirror/lsp-client ─ postMessage
│ Run ─► /api/compile (self-hosted Go Playground, gVisor)
└──────────────────────────────────────┘
```

| Path | What |
|---|---|
| `analysis/lsplite` | The language server (pure Go, unit-tested natively) |
| `analysis/cmd/analysis` | WASM entry point exposing `lspliteSend` / `lspliteSetTypeData` / `lspliteSetImportIndex` / `lspliteDocsNeeded` / `lspliteDocsPrefetch` / `lspliteSetDocs` / `lspliteOnNotify` |
| `analysis/cmd/gendata` | Generates the type data (stdlib + `x/tour` export data), the auto-import index and the per-package docs, loaded next to the WASM |
| `analysis/cmd/complharness` | Completion test harness: scores lsplite's completions against gopls (`analysis/internal/complharness`) |
| `analysis/internal/fuzzy` | gopls's fuzzy matcher (copied, BSD-3), used to filter and score completions |
| `analysis/cmd/gencontent` | Converts the Tour of Go's present files into lesson JSON and programs (`make content`; output committed) |
| `web/src/lsp` | Worker that hosts the WASM + postMessage transport for the LSP client |
| `web/src/editor` | CodeMirror setup, keymaps, vim ex commands, themes |
| `web/src/runner.ts` | Runs code on the Go Playground backend |
| `deploy/` | Production images (Caddy + self-hosted golang/playground), compose file and deploy script; see [docs/DEPLOY.md](docs/DEPLOY.md) |
| `web/src/content` | Lessons generated from the Tour of Go: `tour/` (lesson tree and chapters), `code/<chapter>/*.go` (programs); `checks/*.go` (our exercise checks) |

## Development

Requirements: Go 1.24+, Node 22+.

```bash
make setup   # npm ci + build the WASM language server
make dev     # http://localhost:5173 (rebuilds WASM first)
make test    # go vet + go test + completion harness (fails below lsplite's floor) + TS typecheck
make build   # production bundle in web/dist
```

After changing Go code in `analysis/`, re-run `make wasm` and reload the page.

The dev server proxies `/api/compile` to `play.golang.org`. Production
self-hosts [golang/playground](https://github.com/golang/playground) behind the
same path, running programs in gVisor.

The production build includes a service worker (`web/src/sw/`): after the
first visit, lessons, the editor and the language server work offline. Serve
`index.html` and `sw.js` with `Cache-Control: no-cache` (everything under
`assets/` is content-hashed). A new deployment shows "A new version of the
site is available" with a Reload button in open tabs.

## Deployment

https://gotour.gbrzeczek.dev runs on a self-hosted server behind a Cloudflare
Tunnel. Pushing a tag `vMAJOR.MINOR.PATCH` on a commit in `main` runs CI on it,
builds four images (Caddy with the static app, and the playground's
frontend, sandbox and gVisor runner) to ghcr.io, and deploys them over
Tailscale SSH. Setup, the security model, rollback and maintenance:
[docs/DEPLOY.md](docs/DEPLOY.md).

## Shortcuts

Press `?` (outside the editor), click ⌨ in the header, or type `:keys` in vim
for the shortcut sheet, where the app commands can be rebound (kept in the
browser). The defaults:

| Keys | Action | Vim ex |
|---|---|---|
| `Ctrl/⌘-Enter` | Run | `:run` |
| `Ctrl/⌘-Shift-Enter` | Check the exercise (on exercise pages) | `:check` |
| `Shift-Alt-F` | Format (gofmt) | `:format` |
| `F2` | Rename the identifier under the cursor | |
| `Ctrl/⌘-Shift-Space` | Signature help | |
| `Alt-→` / `Alt-←` | Next / previous page | `:next` / `:prev` |
| | Lesson list | `:toc` |
| | Reset the page's program | `:reset` |
| `?` | Shortcut sheet | `:keys` |

Pages have their own URL (`#/basics/3`); your edits to each program are kept
in the browser (localStorage), and so is your progress (IndexedDB: pages
visited and exercise checks passed, shown in the lesson list).

## Roadmap

See [docs/PLAN.md](docs/PLAN.md) for the full implementation plan. In short:

1. **Editor MVP** (done): highlighting, vim, themes, shortcuts, syntax diagnostics, gofmt, run.
2. **Type checking** (done): stdlib + `x/tour` type data, compiler-identical errors, remove-unused-import fix.
3. **Completion test harness** (done): generated mid-edit cases, gopls as the reference.
4. **Completion** (done): scope-aware, expected-type ranking, mid-edit recovery, deep completion, call snippets, keywords; at or above gopls on the harness.
5. **Signature help, auto-import, hover docs, rename** (done): signature help on `(` and `,`; members of packages not imported yet, with the import added (and an "Add import" quick fix); hover with standard-library docs loaded per package; rename that refuses shadowing, collisions and broken interfaces.
6. **Content pipeline** (done): the BSD-licensed Tour of Go converted at build time (`make content`), lesson tree with chapters, attribution page, a check for every exercise (Loops and Functions, Slices, Maps, Fibonacci closure, Stringers, Errors, Readers, rot13Reader, Images, Equivalent Binary Trees, Web Crawler).
7. **Offline and polish** (done): code splitting (first paint 219 → 20 KB gzip), service worker (works offline after the first visit; Run needs the network), docs on completion items, progress in IndexedDB, shortcut sheet (`?`) with rebindable keys, mobile layout.

Contributors and coding agents: see [AGENTS.md](AGENTS.md).

## Third-party code

- The lessons (text, programs and images under `web/src/content/tour`,
  `web/src/content/code` and `web/public/tour`) are converted from
  [A Tour of Go](https://go.dev/tour/) (`golang.org/x/website`,
  `_content/tour`), BSD-3-Clause, © The Go Authors; the license is in
  `web/src/content/tour/LICENSE`. This is an independent project, not the
  official Tour; our changes to the text are listed in
  `analysis/internal/gencontent/overrides.go`.

- Hover and signature-help docs are generated from the Go standard library's
  and `golang.org/x/tour`'s doc comments (BSD-3-Clause, © The Go Authors).
- `analysis/internal/fuzzy` is copied unchanged from
  `golang.org/x/tools/gopls/internal/fuzzy` (gopls v0.20.0), BSD-3-Clause,
  © The Go Authors; its license is in that directory. lsplite's completion
  scoring (`analysis/lsplite/complete.go`) follows gopls's rules but is our
  own code.
- The production `/api/compile` is built from
  [golang/playground](https://github.com/golang/playground) (BSD-3-Clause,
  © The Go Authors) at a pinned commit, with our patch
  `deploy/playground/sandbox-hardening.patch`; its license ships in the
  images. None of its code is copied into this repository.
