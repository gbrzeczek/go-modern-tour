# AGENTS.md

Instructions for coding agents working in this repository. The plan and the
reasons behind decisions are in [`docs/PLAN.md`](docs/PLAN.md): read it before
starting a feature, and update it when a phase lands or a decision changes.

## Layout

- `analysis/`: Go module. `lsplite/` is the language server (pure Go, tested
  natively); `cmd/analysis/` is the WASM entry point (`js && wasm` build tag).
- `web/`: Vite + SolidJS 1.x + CodeMirror 6. `src/lsp/` (worker + transport),
  `src/editor/` (editor setup, keymaps, themes), `src/runner.ts`, `src/content/`.
- `docs/`: plan and design notes.

## Commands

```bash
make setup   # npm ci + build the WASM
make dev     # dev server on :5173 (rebuilds WASM first)
make test    # go vet, go test, wasm vet, TS typecheck — run before every commit
make build   # production bundle
make wasm    # after any change under analysis/
```

## Rules

- `make test` must pass before committing. Add Go unit tests for every
  lsplite feature; test the server through `Server.Handle` with JSON-RPC strings.
- The server speaks plain LSP JSON-RPC strings. Keep it transport-agnostic:
  nothing in `lsplite` may import `syscall/js`.
- LSP positions are UTF-16. Always convert with `lsplite.OffsetOf` /
  `PositionOf`, never raw byte columns.
- Keep data (type data, symbol and doc indexes) out of the core WASM; load it
  lazily. Watch the size budgets in `docs/PLAN.md` and report bundle-size
  changes in PR descriptions.
- Highlighting and vim must never wait for the worker.
- `web/src/lsp/analysis.wasm` and `wasm_exec.js` are build outputs (gitignored).
- Solid stays on 1.x until vite-plugin-solid supports Solid 2.
- Code copied from gopls / x/tools (BSD-3) keeps its license header and is
  noted in the README. Tour of Go content keeps its BSD attribution. Use our
  own name and branding; never present this as the official Tour.
- Lesson text in `web/src/content/lessons.ts` is a placeholder until the
  content pipeline (phase 6) lands.
- In sandboxed environments the dev proxy honours `HTTPS_PROXY` (see
  `web/vite.config.ts`).
