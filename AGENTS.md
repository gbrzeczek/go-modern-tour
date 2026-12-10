# AGENTS.md

Instructions for coding agents working in this repository. The plan and the
reasons behind decisions are in [`docs/PLAN.md`](docs/PLAN.md): read it before
starting a feature, and update it when a phase lands or a decision changes.

## Layout

- `analysis/`: Go module. `lsplite/` is the language server (pure Go, tested
  natively); `cmd/analysis/` is the WASM entry point (`js && wasm` build tag);
  `typedata/` is the type-data archive format, `importindex/` the
  auto-import index and `docindex/` the per-package docs (hover, signature
  help); `cmd/gendata/` + `internal/gendata/` generate all three
  (the importable package list is `gendata.Packages`); `cmd/complharness/` + `internal/complharness/` are the
  completion test harness (lsplite vs a recorded gopls baseline);
  `internal/fuzzy/` is gopls's fuzzy matcher (copied, BSD).
- `web/`: Vite + SolidJS 1.x + CodeMirror 6. `src/lsp/` (worker + transport),
  `src/editor/` (editor setup, keymaps, themes), `src/runner.ts`, `src/content/`.
- `docs/`: plan and design notes.

## Commands

```bash
make setup   # npm ci + build the WASM
make dev     # dev server on :5173 (rebuilds WASM first)
make test    # builds the WASM, then go vet, go test, wasm vet, TS typecheck — run before every commit
make build   # production bundle
make wasm    # after any change under analysis/ (also regenerates typedata.bin, imports.json, docs/)
make baseline      # after changing the corpus or the case generator: installs gopls v0.20.0, rewrites the gopls baseline
make floor         # after improving completion: records lsplite's scores as the floor make test enforces
make harness-full  # live gopls must match the baseline (CI runs this); add TOUR_DIR=... for the real Tour
```

Optional checks:

```bash
# Every real Tour program vs the compiler (needs the x/website sources):
TOUR_DIR=$(go env GOMODCACHE)/golang.org/x/website@<version>/_content/tour go test ./lsplite -run TourCorpus
# Completion harness with per-case ranks (gopls vs lsplite):
cd analysis && go run ./cmd/complharness -v
# Check latency in WASM (env -i: wasm_exec rejects a large environment):
env -i PATH="$PATH" HOME="$HOME" GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" -run '^$' -bench . ./lsplite
```

## Rules

- `make test` must pass before committing. Add Go unit tests for every
  lsplite feature; test the server through `Server.Handle` with JSON-RPC strings.
- The server speaks plain LSP JSON-RPC strings. Keep it transport-agnostic:
  nothing in `lsplite` may import `syscall/js`.
- Diagnostics must match the compiler. Add a broken program to
  `brokenPrograms` in `lsplite/check_test.go` for every new error case; the
  test compares against `go build`. Lesson programs live in
  `web/src/content/code/*.go` and must check clean.
- Completion quality is measured by `internal/complharness`. `make test`
  fails if lsplite scores below `testdata/lsplite-floor.json` in any kind;
  run `make floor` after an improvement, and never lower the floor without
  saying why in the commit. Changing a lesson program or
  `lsplite/testdata/valid` changes the case set: run `make baseline` and
  `make floor`, and commit both files. Completion scoring mirrors gopls
  (`lsplite/complete.go`); tune against the fast corpus, then check the real
  Tour (`make harness-full TOUR_DIR=...`) so rules don't overfit.
- Completion in the editor goes through our own source
  (`web/src/lsp/completion.ts`), not lsp-client's: it applies
  `additionalTextEdits` of snippet items (auto-import needs both).
- Rename refuses anything that would change what an identifier denotes: it
  re-checks the result and compares every identifier's object
  (`lsplite/rename.go`). Add a test to `TestRenameConflicts` for every new
  refusal.
- Quick fixes travel in `Diagnostic.data.fixes` (see `web/src/lsp/diagnostics.ts`);
  also serve them from `textDocument/codeAction`.
- LSP positions are UTF-16. Always convert with `lsplite.OffsetOf` /
  `PositionOf`, never raw byte columns.
- Keep data (type data, symbol and doc indexes) out of the core WASM; load it
  lazily. Watch the size budgets in `docs/PLAN.md` and report bundle-size
  changes in PR descriptions.
- Highlighting and vim must never wait for the worker.
- `web/src/lsp/analysis.wasm`, `typedata.bin`, `imports.json`, `docs/` and
  `wasm_exec.js` are build outputs (gitignored). Docs are fetched per
  package on demand: the worker asks `Server.DocsNeeded` before each
  request. `golang.org/x/tour` stays in go.mod through
  `internal/gendata/tourdeps.go`, which has a build tag that is never set.
- Solid stays on 1.x until vite-plugin-solid supports Solid 2.
- Code copied from gopls / x/tools (BSD-3) keeps its license header and is
  noted in the README. Tour of Go content keeps its BSD attribution. Use our
  own name and branding; never present this as the official Tour.
- Lesson text in `web/src/content/lessons.ts` is a placeholder until the
  content pipeline (phase 6) lands.
- In sandboxed environments the dev proxy honours `HTTPS_PROXY` (see
  `web/vite.config.ts`).
