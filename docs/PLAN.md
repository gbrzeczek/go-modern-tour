# Implementation plan

Living document. Update it when a decision changes or a phase lands.

## Goal

An interactive Go tutorial in the spirit of *A Tour of Go*, with an editor
that feels like a real one: syntax highlighting, language intelligence
(diagnostics, formatting, smart completion, hover docs, auto-import, rename),
vim mode, keyboard shortcuts, color schemes. It must be fast on mid-range
phones.

## Key decisions

| Area | Decision | Why / alternatives rejected |
|---|---|---|
| Editor | CodeMirror 6 | Small and modular, only renders what's on screen, works on mobile. Monaco: several MB, weak on mobile, worse vim. |
| Vim | `@replit/codemirror-vim` | Most complete browser vim (registers, macros, visual block, `:s`, `.`). |
| Highlighting | Lezer (`@codemirror/lang-go`) | Incremental and native to CodeMirror. tree-sitter (`web-tree-sitter`) adds about 200 KB of WASM for no gain on Go. |
| LSP client | `@codemirror/lsp-client` | Official; completion, hover, signature help, diagnostics, formatting, rename. |
| App shell | Vite + SolidJS 1.x | No virtual DOM, small runtime. Solid 2 waits for vite-plugin-solid support. |
| Language intelligence | **lsplite**: our own single-file Go LSP compiled to WASM, in a Web Worker | gopls can't run in a browser (it runs `go list` and needs a real filesystem). Server-side gopls means hosting and latency. Tour code is single-file and uses fixed imports, which is what makes our own server feasible. |
| Protocol boundary | Plain LSP JSON-RPC strings over postMessage | Lets a server-side gopls replace or augment the worker with no editor changes. |
| Running code | Go Playground backend at `/api/compile`; Yaegi-in-WASM fallback later | Matches real Go (goroutines, `time`). A WASM build of the real compiler is tens of MB. |
| Content | Convert the BSD-licensed Tour of Go (`golang.org/x/website/tour`) at build time | Keep license and attribution. Use our own name and branding, never present the app as the official Tour. |

## Architecture

```
Main thread                                   Web Worker
┌──────────────────────────────────┐          ┌─────────────────────────────────┐
│ SolidJS shell, lessons            │          │ analysis.wasm (Go)              │
│ CodeMirror 6 + lang-go + vim      │  LSP     │  lsplite: go/parser, go/types,  │
│ @codemirror/lsp-client ───────────┼─JSON────►│  go/format, go/doc indexes      │
│ Run ─► /api/compile (playground)  │  strings │  stdlib + x/tour type data      │
└──────────────────────────────────┘          └─────────────────────────────────┘
Service worker (later): caches app, WASM, data, lessons → works offline
```

Design rules:
- Re-parse and re-type-check the **whole file** on every change. Tour files are
  under 200 lines, so this takes milliseconds. No incremental analysis until
  measurements say otherwise.
- Load standard library type data once and keep it in memory.
- Keep data (type data, symbol and doc indexes) **out of the core WASM**;
  load it lazily, one package at a time.
- LSP positions are UTF-16 (`lsplite.OffsetOf` / `PositionOf`).
- Drop requests that a newer edit has made out of date; the worker is
  single-threaded and can't interrupt work in progress.

## Phases

### Phase 1: Editor MVP (done)
Highlighting, vim + ex commands, themes, shortcuts, syntax diagnostics, gofmt,
Run through the playground, per-lesson code saved in localStorage, CI.

### Phase 2: Type checking
- Build-time tool (`analysis/cmd/gendata`) that writes type data for the
  standard library packages the Tour uses, plus `golang.org/x/tour/{pic,wc,tree,reader}`.
  Must use the same Go toolchain as the WASM build.
- An importer in lsplite that reads that data lazily.
- `go/types` with an `Error` handler: report all type errors and keep partial
  type information for files with errors.
- Remove-unused-import quick fix (falls out of the type errors).
- **Done when:** every placeholder and Tour lesson checks clean; deliberately
  broken variants produce the same errors as `go vet`/`go build`.

### Phase 3: Completion test harness (before completion itself)
- Corpus: every lesson program.
- Generator: delete code at many points (identifier tails, after `.`,
  call arguments, partial statements) and record the expected text.
- Metrics: top-1 / top-5 accuracy, time per request, crashes.
- Oracle: run real **gopls** in CI on the same inputs and compare.
- **Done when:** the harness runs in `make test` and reports a baseline.

### Phase 4: Completion
1. Candidates: innermost scope and parents (`Scope.Innermost`, `LookupParent`);
   selectors via `LookupFieldOrMethod` / method sets; package members for `pkg.`.
2. Expected type from context: assignment left-hand side, call parameter,
   return, struct-literal field, `case`. Rank by `AssignableTo`, fuzzy match,
   scope depth, recent use. The fuzzy matcher and scoring may be copied from
   gopls (BSD) with attribution.
3. **Mid-edit recovery**, in layers:
   (a) insert a placeholder at the cursor (`fmt.▮` → `fmt._`);
   (b) repair the text: close braces and parentheses, finish half-written statements;
   (c) fall back to the last good type information outside the edited region;
   (d) work out what's at the cursor, using gopls's approach as reference.
4. Later: deep completion (`s.f.M`), snippets for function arguments,
   keyword completion.
- **Spike first:** (a) + (c) against the harness. If that covers most cases
  within about a week, the approach holds.
- Estimate: 1–2 weeks for scope-aware completion, 2–3 weeks to make mid-edit
  completion solid, then ongoing edge cases.

### Phase 5: Hover, auto-import, rename, signature help
- **Hover** (3–5 days): build-time `go/doc` index keyed by
  `golang.org/x/tools/go/types/objectpath`; signature via `types.ObjectString`;
  docs for the user's own code from the syntax tree; render doc links.
- **Auto-import** (2–4 days): build-time index of exported standard library
  symbols; completion items carry an edit that adds the import; rank
  ambiguous names (`rand`: math/rand vs crypto/rand) by how common they are.
- **Rename** (about 1 week): collect identifiers via `Info.Defs`/`Info.Uses`;
  check conflicts: names hiding or hidden in scope, field/method collisions,
  interface satisfaction, embedded fields.
- **Signature help**: from the enclosing call and its `types.Signature`.

### Phase 6: Content pipeline
Convert the Tour `.article` / present files into lesson JSON at build time;
attribution page; lesson tree with chapters; optional exercise checking
(`pic`, `wc`, `tree`, `reader`).

### Phase 7: Offline and polish
Service worker; Yaegi WASM runner as fallback; progress in IndexedDB;
shortcut cheat sheet (`?`); configurable keymaps; mobile layout;
code splitting (main bundle is currently 216 KB compressed).

## Budgets

| Thing | Budget |
|---|---|
| Main JS (compressed) | ≤ 150 KB for first paint; editor extras lazy |
| Core analysis WASM (compressed) | ≤ 2.5 MB |
| Diagnostics after a keystroke | ≤ 50 ms (debounced) |
| Completion response | ≤ 30 ms p95 |
| Editor usable while WASM loads | always: highlighting and vim never wait for the worker |

## Risks

| Risk | Mitigation |
|---|---|
| Mid-edit completion feels clunky | Harness first; layered recovery; gopls as oracle |
| WASM size and cold start on phones | Lazy data, service worker cache, compression; TinyGo only if it builds go/types reliably |
| Drift from new Go releases | Toolchain pinned in `go.mod`; regenerate data in CI; harness catches regressions |
| Behavior differs from editors with gopls | Compare against the gopls oracle; document known gaps |
| Playground availability, abuse | Self-host golang/playground or a rate-limited proxy; Yaegi fallback |
