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

### Phase 2: Type checking (done)
- `analysis/cmd/gendata` (logic in `internal/gendata`) loads the importable
  packages with `go/packages` for linux/amd64 (the Playground's platform) and
  writes each as self-contained `gcexportdata` into one archive
  (`analysis/typedata`, written to `web/src/lsp/typedata.bin`). It covers the
  stdlib packages the Tour uses, `golang.org/x/tour/{pic,wc,tree,reader}`, and
  common extras (`slices`, `maps`, `encoding/json`, `net/http`, ...): 55
  packages, 234 KB raw, 122 KB gzipped. It must use the same Go toolchain as
  the WASM build, since the export format follows go/types.
- The worker fetches the archive next to the WASM without blocking it. Until
  it arrives only syntax is checked. `lsplite.Importer` decodes a package on
  its first import, and all packages share one map so types keep one identity.
- `lsplite.Check` runs `go/types` with an `Error` handler and keeps the partial
  `types.Info` in `Analysis` for later features. As the compiler does, it
  reports type errors only when there are no syntax errors. Ranges start at
  the compiler's position and end at go/types' recorded span end, which is
  read by reflection, as gopls does. Body-less functions are reported, which
  go/types allows and the compiler doesn't.
- The remove-unused-import quick fix travels in `Diagnostic.data`, and
  `textDocument/codeAction` serves it too. On the client, a custom
  `publishDiagnostics` handler (`web/src/lsp/diagnostics.ts`) turns it into a
  lint action. `@codemirror/lsp-client` has no code-action UI.
- **Verified:**
  - The placeholder lessons and `testdata/valid` check clean.
  - Broken programs match `go build` line, column and message. The exception
    is two cases where go/types and types2 deliberately place the column
    differently ("not enough arguments", constraint "does not satisfy"); we
    keep the go/types position, as gopls does.
  - All 106 programs of the real Tour (x/website `_content/tour`) match the
    compiler exactly (opt-in `TestTourCorpus`, `TOUR_DIR=...`).
- **Measured (WASM under Node):** 2.8 ms per re-check of a Tour-sized program,
  20 ms for the first check with cold imports. The core WASM grew from 1.25 to
  2.14 MB gzipped, because go/types is linked in.
- **Not covered:** `go vet` analyzers (printf and similar). They could be added
  later from x/tools/go/analysis if lessons need them.

### Phase 3: Completion test harness (done)
- `analysis/internal/complharness` (driver: `cmd/complharness`).
- **Corpus:** the lesson programs and `lsplite/testdata/valid` (the fast
  corpus); optionally all 106 programs of the real Tour (`-tour $TOUR_DIR`).
- **Generator** (deterministic, from `go/types` uses, never declarations):
  `ident` (the tail of an identifier deleted, keeping `len/2` bytes as the
  typed prefix, rest of the file intact), `selector-pkg` / `selector-field`
  (the same after `pkg.` / `x.`), `call-arg` (a whole argument deleted;
  expects the identifier it starts with), `linetail-ident` (as `ident`, but
  the rest of the line is gone too, so the statement is unfinished),
  `linetail-selector` (`fmt.|` with the rest of the line gone). The expected
  identifier is scored by exact label match.
- **Metrics:** top-1 / top-5 accuracy, p50 / p95 time of didChange +
  completion, error replies, and crashes (panics in `Server.Handle`), overall
  and per kind.
- **lsplite side:** `textDocument/completion` is wired up and returns an empty
  list; `completionProvider` is advertised (trigger `.`). That is harmless in
  the editor: lsp-client merges server results with lang-go's own snippets
  (no override), and an empty list adds nothing. The harness calls lsplite
  through `Server.Handle` with the same JSON-RPC messages as the editor.
- **Oracle:** gopls **v0.20.0** (the newest release whose go.mod allows Go
  1.24), driven over stdio JSON-RPC in a temporary module that requires
  `golang.org/x/tour`. Settings: `completionBudget: 0` (no time limit on deep
  completion, so results don't depend on machine speed) and
  `completeUnimported: false` (its candidates depend on the local module
  cache). With these, repeated runs are byte-identical.
- **Baseline decision:** gopls answers on the fast corpus are recorded in
  `internal/complharness/testdata/gopls-baseline.json` (`make baseline`), so
  `make test` needs no gopls and its harness step takes ~0.3 s. `go test`
  fails when the baseline no longer matches the generated cases. CI also
  installs gopls and runs it live (`make harness-full`, `-strict`), failing
  if any rank differs from the baseline.
- **Baseline (gopls v0.20.0; lsplite 0% everywhere, p50 ≈ 0.3 ms, no
  crashes):**

  | kind | fast corpus: cases | top-1 | top-5 | p50 / p95 | real Tour: cases | top-1 | top-5 | p50 / p95 |
  |---|---|---|---|---|---|---|---|---|
  | ident | 182 | 55.5% | 92.3% | 4.5 / 8.4 ms | 1726 | 66.4% | 98.1% | 1.8 / 6.2 ms |
  | selector-pkg | 46 | 63.0% | 95.7% | 2.7 / 4.4 ms | 326 | 35.3% | 98.2% | 1.5 / 3.1 ms |
  | selector-field | 12 | 83.3% | 100% | 2.3 / 4.2 ms | 140 | 76.4% | 100% | 1.7 / 3.0 ms |
  | call-arg | 50 | 36.0% | 62.0% | 5.4 / 7.8 ms | 439 | 36.4% | 85.6% | 2.4 / 5.5 ms |
  | linetail-ident | 182 | 55.5% | 94.0% | 4.3 / 6.9 ms | 1726 | 68.0% | 98.0% | 1.8 / 4.5 ms |
  | linetail-selector | 58 | 29.3% | 50.0% | 3.3 / 10.9 ms | 466 | 22.7% | 42.1% | 2.2 / 7.4 ms |
  | **all** | **530** | **52.1%** | **85.8%** | 4.3 / 8.2 ms | **4823** | **58.2%** | **91.6%** | 1.9 / 5.2 ms |

  The real-Tour run (gopls live, 111 programs) takes about 18 s.
- **Reading the numbers:** empty-prefix cases (`linetail-selector`, short
  identifiers, `call-arg`) are inherently ambiguous; gopls ranks package
  members alphabetically when it has no expected type (`fmt.|` puts
  `Println` 16th). So "match gopls" is the target, not 100%.
- **Open:** no regression gate for lsplite yet (phase 4 should record its own
  numbers and fail on drops); no keyword, snippet or deep-completion cases;
  a Tour baseline is not recorded (it needs the x/website sources).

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
| Core analysis WASM (compressed) | ≤ 2.5 MB (2.14 MB after phase 2) |
| Diagnostics after a keystroke | ≤ 50 ms (debounced; 2.8 ms after phase 2) |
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
