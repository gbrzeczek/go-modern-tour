# Notes for Claude

- Monorepo: `analysis/` (Go module, the in-browser language server) and `web/` (Vite + SolidJS + CodeMirror 6).
- Use the Makefile: `make test` before committing; `make wasm` after any change in `analysis/`.
- `web/src/lsp/analysis.wasm` and `wasm_exec.js` are build outputs (gitignored).
- The server speaks plain LSP JSON-RPC strings; keep it transport-agnostic so a server-side gopls can replace it.
- LSP positions are UTF-16; use `lsplite.OffsetOf` / `PositionOf`, never raw byte columns.
- Solid is pinned to 1.x because vite-plugin-solid does not support Solid 2 yet.
- Lesson content in `web/src/content/lessons.ts` is placeholder text written for this project; real Tour content must keep the BSD license attribution.
