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
| Running code | Go Playground backend at `/api/compile`, self-hosted in production (golang/playground, programs in gVisor); no offline runner | Matches real Go (goroutines, `time`). A WASM build of the real compiler is tens of MB; Yaegi with its stdlib is 8.3 MB gzip and can't run the exercise checks (phase 7). Self-hosted rather than proxied to play.golang.org: no load on the public service, and it compiles with our pinned toolchain, so Run's errors match the editor's (deployment). |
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
Service worker: precaches app, WASM, data, lessons → works offline (phase 7)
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
  identifier is scored by exact label match. Phase 4 added `keyword`,
  `deep` and `call-snippet` (see there); the numbers below are phase 3's.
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
- **Baseline (gopls v0.20.0; lsplite was at 0% everywhere then, p50 ≈ 0.3 ms, no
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
- **Open:** no keyword, snippet or deep-completion cases; a Tour baseline is
  not recorded (it needs the x/website sources). (The lsplite regression
  gate landed in phase 4.)

### Phase 4: Completion (done)
Plan:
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

What landed (`lsplite/complete.go`, `textDocument/completion`):
- **Scoring follows gopls** (`internal/golang/completion`, v0.20.0) so the
  harness compares like with like: every candidate starts at 1.0; × 10 when
  it matches what the context expects; × .99 per scope level outward; nil ÷ 2;
  methods × 0.9 and fields − 0.01 (fields and variables first); unexported
  names of the user's package × 1.1; untyped constants that match × 0.75;
  then × the fuzzy match score of the typed prefix (gopls's matcher, copied
  to `internal/fuzzy` with its BSD license). Sorted by score, then label;
  at most 100 items; `sortText` carries the order.
- **Candidates:** lexical scopes innermost first (`LookupParent` hides names
  declared after the cursor and the left side of `x := |`); `pkg.` → the
  package's exported members; `x.` → method set (of `*T` when addressable)
  and fields including promoted ones; struct-literal keys → only the fields;
  statement keywords at the start of a statement (`case`/`default` × 10 in
  a switch without a default); `struct`/`interface`/`func`/`chan`/`map` in
  type positions.
- **Expectations** (step 2): an exact type from call arguments (variadic
  aware; `append`'s first argument takes the type the call is assigned to),
  assignments, typed `var`, `return`, struct/slice/map literal elements,
  binary operands, `!`, `if`/`for` conditions, map and slice indexes, channel
  sends, switch cases, and a call's result when completing the function
  being called. Coarser kinds where gopls uses them: any number next to an
  untyped constant (`100 * time.▮`), something nillable next to `== nil`,
  a channel after `<-`, something indexable before `[`, something rangeable
  after `range`, convertible values in `T(▮)`, and the core type of a
  generic parameter (`maps.Keys(▮)` wants a map). **Type positions**
  (declarations, literals, element types, type arguments, assertions, type
  switch cases) offer only types and packages; a type argument prefers types
  that satisfy its constraint. One rule goes beyond gopls: when the cursor
  is on `x` in `x.Name`, candidates that have a member `Name` match.
  Inside a type literal under `make`, `new` or a composite literal, the
  wanted type comes from where the value goes (`p[y] = make([]▮, n)` with
  `p [][]uint8` puts `uint8` first). A function whose result count can't
  fill `x, y := ▮` ranks half (as in gopls: `make` above `main`).
- **Mid-edit recovery:** (a) as planned. (b) `repairLine`: when nothing
  follows the identifier on its line, it closes the brackets that the line
  left open, tries `()` after `go`/`defer` and ` {` / ` {}` after
  `if`/`for`/`switch`/`select`/`else`/`func` (anywhere else ` {` would turn
  `f` into a composite literal); the variant with the fewest syntax errors
  wins. (c) and (d) were not built: on the real Tour lsplite returns an
  empty list for 26 of 5592 cases (`if v := math.Po▮` with the rest of the
  line gone, `x, ▮` as a statement), and gopls returns nothing for every
  one of them too.
- **Deep completion** (step 4), after gopls: a breadth-first search from
  each candidate through fields, methods without parameters (`f().x`) and
  package members, depth penalty 0.1 per step, only the best 3 deep items
  kept, labels like `t.Name` / `time.Now().Unix`. Three rules go beyond
  gopls, each checked on the real Tour: a deep item `a.b` needs the typed
  prefix to match `b` and not `a` (so nothing typed, `ti` → `time.April`,
  `m` → `math.Max` or `err` → `errors.As` don't push the plain name down);
  chains through a package stop at its members (no `time.Now().Format`).
  Without them deep search cost about 4 points of linetail-ident top-1 on
  the Tour; with them it costs none there and the search is skipped when
  nothing is typed.
- **Call snippets** (step 4): when the client supports snippets (the editor
  does), functions insert `name(${1:})` or `name()`, as gopls does without
  placeholders; not when `(` already follows, and not for `unsafe`
  builtins. **Keywords:** statement keywords where a statement starts, as
  before; now measured.
- **Regression gate:** `internal/complharness/testdata/lsplite-floor.json`
  records lsplite's top-1/top-5 hit counts per kind on the fast corpus.
  `make test` (and `go test`) fail if any kind drops below it or the case
  count changes; the report says when lsplite is above it. `make floor`
  rewrites it; a drop needs a reason in the commit.
- **Harness additions** (phase 3's harness, extended for step 4): kinds
  `keyword` (a statement keyword cut short, rest of the line gone),
  `deep` (a field chain `x.f` replaced by half its last name; expects the
  label `x.f`) and `call-snippet` (a called name cut short on an unfinished
  line; a hit only if the item inserts `name(`). Both servers are told the
  client supports snippets, like the editor; gopls then also offers its
  statement and postfix snippets, which moved a few of its old numbers.
  `call-arg` and `linetail-ident` cases also accept the whole field chain
  (`i.w` when the argument was `i.w`), since completing it is right too.
- **Results** (top-1 / top-5; gopls v0.20.0 on the same cases):

  | kind | fast: gopls | fast: lsplite | real Tour: gopls | real Tour: lsplite |
  |---|---|---|---|---|
  | ident | 54.9 / 86.8% | 76.4 / 98.4% | 64.1 / 93.0% | 80.9 / 99.6% |
  | selector-pkg | 63.0 / 95.7% | 65.2 / 95.7% | 35.3 / 98.2% | 35.9 / 98.2% |
  | selector-field | 83.3 / 100% | 91.7 / 100% | 76.4 / 100% | 80.0 / 100% |
  | call-arg | 38.0 / 62.0% | 52.0 / 64.0% | 36.9 / 84.3% | 49.9 / 89.3% |
  | linetail-ident | 54.4 / 91.8% | 68.7 / 95.1% | 66.6 / 96.2% | 72.7 / 97.7% |
  | linetail-selector | 29.3 / 50.0% | 31.0 / 53.4% | 22.7 / 42.1% | 24.5 / 44.2% |
  | keyword | 59.3 / 100% | 59.3 / 100% | 79.5 / 98.6% | 79.5 / 98.2% |
  | deep | 71.4 / 85.7% | 85.7 / 85.7% | 64.4 / 70.0% | 66.7 / 97.8% |
  | call-snippet | 56.2 / 93.8% | 60.4 / 93.8% | 50.7 / 97.2% | 52.8 / 98.5% |
  | **all** | **52.6 / 84.8%** | **65.4 / 89.7%** | **57.4 / 89.7%** | **66.0 / 93.3%** |

  Much of the lead over gopls comes from the `x.Name` rule and from the
  deep-completion rules above. The deep rules were tuned on the real Tour
  as well as the fast corpus (the first pass was tuned on the fast corpus
  only). On the fast corpus, deep search costs 3 ident and 6 linetail-ident
  top-1 hits against the first pass (`http.NoBody` above `nil` for `n`,
  `strings.LastIndex` above `len` for `l`: gopls ranks them the same way);
  the floor was lowered for those.
- **Cost:** native p50 ≈ 0.3 ms per didChange + completion on the real Tour
  (gopls ≈ 2 ms). In WASM (Node) `BenchmarkComplete` takes ≈ 1.0 ms after
  `strings.` and ≈ 3.0 ms for a typed prefix in a program with ten imports
  (the deep search). Core WASM 2.22 MB compressed (2.14 before phase 4).
- **Editor:** `@codemirror/lsp-client` keeps lang-go's snippets alongside
  our items. CodeMirror re-sorts by its own match quality and uses
  `sortText` only to break ties, so our order shows among equally good
  prefix matches (the usual case while typing an identifier).
- **Left for later phases:** unimported packages (phase 5, auto-import);
  literal candidates (`&T{}`, `make(...)`, which gopls offers; not planned
  yet); snippets with parameter placeholders; recovery layers (c)/(d) if a
  case that needs them shows up. In the editor, lang-go's own keyword
  snippets can appear next to our keyword items.

### Phase 5: Signature help, auto-import, hover, rename (done)
Plan:
- **Signature help**: from the enclosing call and its `types.Signature`.
- **Auto-import** (2–4 days): build-time index of exported standard library
  symbols; completion items carry an edit that adds the import; rank
  ambiguous names (`rand`: math/rand vs crypto/rand) by how common they are.
- **Hover** (3–5 days): build-time `go/doc` index keyed by
  `golang.org/x/tools/go/types/objectpath`; signature via `types.ObjectString`;
  docs for the user's own code from the syntax tree; render doc links.
- **Rename** (about 1 week): collect identifiers via `Info.Defs`/`Info.Uses`;
  check conflicts: names hiding or hidden in scope, field/method collisions,
  interface satisfaction, embedded fields.

**Editor check first** (production build, headless Chromium): completion
items, call snippets (`fmt.Pri` → `fmt.Print(▮)`), deep items (`Na` →
`t.Name`) and lang-go's snippets (`forloop`, `forrange`) all worked. One
problem: lang-go's names from the syntax tree showed next to ours (`greet`
twice, one without a type). `web/src/lsp/completion.ts` now replaces
lsp-client's and lang-go's completion sources: the server's items, or
lang-go's names and keywords only while the server has none (before the
type data arrives), plus lang-go's snippets. It also applies
`additionalTextEdits` of snippet items, which lsp-client drops.

What landed:
- **Signature help** (`lsplite/signature.go`, `textDocument/signatureHelp`,
  triggers `(` and `,`): the innermost call whose parentheses hold the
  cursor (not across a function literal's body), its signature formatted
  like gopls (`Printf(format string, a ...any) (n int, err error)`), the
  parameters as UTF-16 offset pairs into the label, and the active
  parameter by argument index (variadic: the last parameter stays active;
  past the end of a non-variadic call none is). Generic calls show the
  instantiated signature, or the type parameters while the arguments
  don't determine them yet. Builtins use the signatures of the `builtin`
  package's documentation. Unfinished lines (`fmt.Printf("%d", ▮` with
  nothing after) go through `repairLine`. Conversions get nothing. The
  editor also asks for it after accepting a call snippet, since no `(` was
  typed. WASM: 5.8 ms per didChange + signatureHelp on an unfinished line
  of a Tour-sized program (two checks: the broken text, then the repaired
  one).
- **Auto-import** (`importindex/`, `lsplite/imports.go`, `complete.go`):
  - **Index**: `cmd/gendata` writes `web/src/lsp/imports.json` next to the
    type data: for each importable package its path, name, exported names
    with their kind, and how common it is: the number of Go files in the
    toolchain's own `$GOROOT/src` that import it, tests included, leaving
    out `cmd`, `runtime` and `internal` (they import `unsafe` and low-level
    packages far more than ordinary code). That gives math/rand 66,
    crypto/rand 50, math/rand/v2 14; it is computed at build time (≈ 0.1 s)
    from the pinned toolchain, so it is reproducible. 27.7 KB raw, 9.1 KB
    gzipped. The worker fetches it after the type data; until then
    nothing is offered for import. `crypto/rand` joined the importable
    packages (type data 239 KB raw, 124 KB gzipped, was 234 / 122).
  - **Members** (`pkg.▮` with nothing named `pkg` in scope): every package
    of that name is decoded from the type data (the importer keeps it), so
    its members go through the normal scoring, expected type and call
    snippets included; each item carries an `additionalTextEdits` import.
    Same-name packages are weighted by how common they are (the most
    common × 1, the others down to × 0.5 in proportion), so `rand.Int`
    offers math/rand's first. The index's names only serve when a package
    is missing from the type data. gopls (`completeUnimported`) scores
    these by the prefix alone and lists same-name packages by path
    (crypto/rand first).
  - **Package names** (an identifier being typed): importable packages
    whose name starts with the prefix and that nothing in scope hides,
    at most five, scored as gopls scores a standard-library package
    ((1 + 0.1×7)/2) × commonness; and, like names in scope, × 10 when the
    package has the member that follows (`rand▮.Intn` wants math/rand).
    Nothing without a prefix, as in gopls. Type positions get only types.
  - **The import edit** keeps the file gofmt-clean: sorted inside a block,
    standard library first and other paths (x/tour) in a second group;
    `import "fmt"` becomes a block; no imports → after the package clause.
  - **Quick fix**: `undefined: pkg` where `pkg.` follows gets one "Add
    import" fix per package of that name, most common first (as
    `Diagnostic.data.fixes` and from `textDocument/codeAction`).
  - **Editor**: our completion source applies the import edit and the call
    snippet together (lsp-client drops `additionalTextEdits` of snippet
    items). Checked in Chromium: `strings.ToU` → `ToUpper(▮)` plus the
    import and the signature tooltip; the lint tooltip's "Add import
    \"math\"" fixes a hand-typed `math.Sqrt`.
  - **Harness**: two kinds remove an import spec. `unimported`: a use's
    member is cut (`strings.ToU▮`); a hit also needs the item's edits to
    import that very path (math/rand, not crypto/rand). `unimported-pkg`:
    the package name is cut (`str▮.ToUpper`). gopls answers these from a
    second process with `completeUnimported: true` (the main one keeps it
    off for the other kinds). Its member answers come from its built-in
    standard-library table and are deterministic; its package names come
    from a background scan of GOROOT and the module cache and vary from
    run to run (it also offers internal packages such as `httpguts`), so
    `-strict` skips `unimported-pkg` and its gopls numbers are indicative.

    | kind | fast: gopls | fast: lsplite | real Tour: gopls | real Tour: lsplite |
    |---|---|---|---|---|
    | unimported | 23.9 / 37.0% | 65.2 / 95.7% | 10.7 / 17.7% | 35.5 / 97.9% |
    | unimported-pkg | ≈ 35 / 78% | 93.5 / 100% | 13.8 / 90.8% | 98.5 / 100% |

    `unimported` matches lsplite's own `selector-pkg` (65.2 / 95.7% fast,
    35.9 / 98.2% real Tour), the ceiling once the import is known. gopls's
    misses: no expected type, prefix-only order, and no answer at all for
    `fmt.Pri▮` when the file has no imports left. Other kinds are unchanged.
  - **Cost** (WASM): 0.75 ms per didChange + completion for `strings.ToU▮`
    unimported; the first `rand.▮` of a session, which decodes three
    packages, 2.6 ms.
- **Hover** (`lsplite/hover.go`, `docindex/`, `textDocument/hover`):
  - **Code**: the object under the cursor as Go: `types.ObjectString` with
    other packages qualified by name (`func fmt.Println(a ...any) (n int,
    err error)`, `func (*strings.Builder) WriteString(s string) (int,
    error)`, `field Method string`, constants with their value); types as
    a gofmt-formatted declaration followed by their methods (at most 30),
    other packages' structs without their unexported fields ("// contains
    filtered or unexported fields", as in gopls); builtins with the
    signatures of the `builtin` package's docs; packages (also on the
    import path) as `package fmt // import "fmt"`.
  - **Docs of other packages**: `cmd/gendata` renders every exported
    object's doc comment (functions, types, methods, fields, interface
    methods, variables, constants, the package itself) to Markdown with
    `go/doc/comment`, doc links becoming pkg.go.dev links, and keys it by
    `golang.org/x/tools/go/types/objectpath`. The keys are computed on the
    same source-checked `types.Package` that is exported (the type data
    comes out byte-identical to loading from compiler export data), and a
    test resolves every key in the decoded type data. `builtin` and
    `unsafe` are keyed by name. One file per package
    (`web/src/lsp/docs/<path>.json`, 58 files, 927 KB raw, 240 KB gzipped
    in all; fmt 7.9 KB, strings 4.1 KB, net/http 33 KB gzipped).
  - **Loaded on demand**: before handing a message to the server the
    worker asks `lspliteDocsNeeded(msg)` which package's file the request
    needs (hover: the object's package; signature help: the called
    function's); it fetches that file once, installs it with
    `lspliteSetDocs`, then handles the message. Messages are queued, so
    order is kept. Until a file arrives (or if it is missing) hover shows
    the code without docs.
  - **The user's own code**: the doc comment from the syntax tree (a
    declaration's, a field's or spec's line comment, a group's doc),
    rendered the same way; links to imported packages point to
    pkg.go.dev, links to the user's names stay text (only exported names
    are doc links, per the doc comment syntax).
  - A "`fmt.Println` on pkg.go.dev" link closes hovers of exported objects
    of other packages (`#Type.Method` / `#Type.Field` anchors from the
    objectpath). Signature help shows the same docs.
  - **Cost** (WASM): 0.19 ms per hover, 2.6 ms with the didChange before it
    (Tour-sized program). `go/doc/comment`, `go/format` and objectpath are
    now in the core WASM.
- **Rename** (`lsplite/rename.go`, `textDocument/rename` and
  `textDocument/prepareRename`, F2 in the editor):
  - **What is renamed**: every identifier whose object (`Info.Defs` /
    `Info.Uses`, instantiated generics mapped to their origin) is a
    target. Targets beyond the object itself: for a type, the embedded
    fields named after it (`d.Base` follows `Base`), and renaming an
    embedded field renames its type; for a method, the methods of that
    name of the file's interfaces the receiver implements, and of the
    file's other types implementing those interfaces, closed transitively
    (renaming `Shape.Area` renames `Sq.Area` and the calls, not an
    unrelated `Other.Area`); a type switch's variable in every clause and
    its declaring identifier; an import's name (the spec gets a name, or
    loses one that becomes the package's own); labels.
  - **Refused up front** (with a message saying why): not an identifier,
    `_`, built-ins, objects of other packages (also embedded fields of
    their types), `main` and `init`, a name already declared in the same
    scope or, for package-level names, imported; a field or method
    colliding with any field or method of the same type, promoted ones
    included (`LookupFieldOrMethod`); files with syntax errors.
  - **Then checked by re-checking**: the renamed text is type-checked and
    every identifier must denote the same object as before, positions
    mapped through the edits. A renamed reference that resolves elsewhere
    is shadowed ("the reference on line 9 would refer to variable total
    (line 8) instead"); another reference that now resolves to the renamed
    object is hidden by it ("it would hide variable limit (line 3),
    referenced on line 7"). More type errors than before also refuse the
    rename, with the first new one: that covers implementations of other
    packages' interfaces (`String` of a `fmt.Stringer`, `Error` of an
    `error`) and anything the explicit checks miss. One check costs about
    as much as a keystroke's.
  - **Tests** for each conflict and each kind of target, through
    `Server.Handle`; renaming every declared identifier of the corpus to a
    fresh name succeeds and checks clean (60 renames; with `TOUR_DIR`, 571
    on the real Tour), refusing only methods other packages' interfaces
    need and embedded fields of other packages' types.
  - **Editor**: lsp-client's F2 dialog; a refusal shows "Rename request
    failed: <reason>". lsp-client does not call `prepareRename`; it is
    served and advertised for other clients.
  - **Cost** (WASM): 2.9 ms to rename a type used throughout a Tour-sized
    program.
- **Size**: core WASM 2.31 MB gzip -9 after phase 5 (2.22 MB after phase
  4; vite's own gzip reports 2.35 MB): +89 KB in all, of which signature
  help, auto-import and hover (go/doc/comment, objectpath) 60 KB and
  rename 29 KB. 190 KB left in the budget.
- **Left open**: completion items carry no documentation (moved to phase
  7; lsp-client would show `documentation`, but sending it with every item
  is wasteful and it has no `completionItem/resolve`); unimported completion doesn't offer
  deep items or `pkg.Name` without the `pkg.` typed (gopls doesn't
  either); rename is single-file, like everything in lsplite; gopls's
  `unimported-pkg` answers vary by run, so that kind is not
  strict-compared.

### Phase 6: Content pipeline (done)
Plan: convert the Tour `.article` / present files into lesson JSON at build
time; attribution page; lesson tree with chapters; optional exercise
checking (`pic`, `wc`, `tree`, `reader`).

**Converter** (`analysis/cmd/gencontent`, logic in `internal/gencontent`;
`make content`):
- **Source:** `golang.org/x/website@v0.0.0-20261209181913-f9a3e6f09829`,
  `_content/tour` (pinned in `gencontent.Version` with its checksum-database
  hash `gencontent.Sum`). It can't be a requirement of our module: its
  go.mod needs Go 1.26 (and would pull its newer x/tools into ours). For
  the same reason `go mod download` refuses it under `GOTOOLCHAIN=local`
  (as in CI) and otherwise downloads a Go 1.26 toolchain just to fetch a
  zip. So the converter uses the module cache if the module is there, and
  otherwise fetches the zip from `$GOPROXY` itself, checks it against
  `Sum` (x/mod `dirhash`) and keeps only `LICENSE` and `_content/tour`
  in the user cache directory.
- **Parsing** uses `golang.org/x/tools/present`, the parser the hosted Tour
  uses (`x/website/internal/tour`), with its playground preparation
  (`#appengine:` lines kept, the local-install line after them dropped).
  We render the elements ourselves (`render.go`): paragraphs and lists
  with present's inline markup (`code`, *bold*, _italic_, links),
  indented blocks as `<pre><code>`, `.image` as `<img>` with a text
  alternative (the sources have none; `imageAlt`), and the `.play`
  program as the page's code (present drops the `//go:build OMIT`
  lines, as on the hosted Tour). Anything else (`.html`, `.iframe`, a
  second program on a page) fails the conversion, so upstream additions
  get a deliberate rendering.
- **Links:** site-relative links point to go.dev; `/tour/<chapter>/<n>`
  becomes the in-app route `#/<chapter>/<n>` and must name an existing
  page; the Tour's "next page" (`javascript:click('.next-page')`) and
  `/tour/list` become in-app actions (`data-action="next"` / `"toc"`);
  external links open in a new tab. Any other `javascript:` link, or a
  link present could not parse, fails the conversion.
- **Overrides** (`overrides.go`) replace text that describes the official
  Tour's interface: the welcome page explains this site's editor
  (shortcuts, vim, language features) instead of the Tour's buttons;
  "Go local" (translations of the official Tour) and "Go offline"
  (installing the official Tour) are left out; the part "Using the tour"
  is "Getting started". Each replacement must match exactly once, so a
  change upstream fails loudly instead of leaving stale text. Lesson text
  about Go is never changed. Each override's reason is listed on the
  attribution page.
- **Output:** `web/src/content/tour/index.json` (the tree: parts =
  the Tour's modules, chapters = its `.article` files with their page
  titles, the source version, the list of changes),
  `tour/chapters/<id>.json` (each page's HTML, program path and code),
  `tour/LICENSE` (x/website's), the programs as
  `web/src/content/code/<chapter>/<file>.go` (93), images in
  `web/public/tour/`. JSON is indented with sorted-by-struct fields, so
  runs are byte-identical.
- **Decision: the generated content is committed**, not a build output:
  (1) the x/website module is a 169 MB download and needs network access;
  keeping it out of `make setup` / `make test` / `make build` keeps them
  fast and offline-capable; (2) the lesson programs are inputs of
  committed test data (the gopls baseline, the floor, the check tests),
  which must change together with them in one reviewable commit; (3) our
  overrides and any upstream change show up as a reviewable diff. The
  cost is a second copy of each program (in its chapter JSON and as a
  `.go` file); a test checks that they agree. `make content-check` (in
  CI) regenerates from the pinned version and fails on any difference.
- **Tests:** a small Tour in the real format (excerpts of values.js and
  concurrency.article) covers sections, programs, images, `<pre>`,
  lists, links, the playground preparation, the failure cases and
  determinism; `TestCommittedContent` checks the committed files agree
  (every program belongs to a page, images exist, no unconverted links);
  `TestRealTour` (opt-in, `TOUR_DIR`) compares a fresh conversion of the
  real Tour with the committed files.
- **Lesson programs that don't compile on purpose:** 9 of the 93 (the
  exercise stubs, `exported-names.go` and `interfaces.go`, which show an
  error). They are listed with their errors in `lessonErrors`
  (`lsplite/check_test.go`), which must match lsplite exactly and the
  compiler too (`TestLessonErrorsMatchCompiler`); every other lesson
  program must check clean.
- **Completion corpus:** the lesson programs replaced the three
  placeholders, so the fast corpus is now essentially the real Tour (93
  lesson programs + 2 test programs; the Tour's 13 solutions are not
  lessons): 4673 cases instead of 704. The gopls baseline was re-recorded
  (735 KB, was 114 KB; `make baseline` takes about a minute) and the
  floor re-recorded for the new case set (no kind's score was lowered on
  an unchanged case set). `make test`'s harness step takes ~3 s (was
  0.3 s). lsplite / gopls, top-1 / top-5: all 65.0 / 93.5% vs 52.9 /
  85.5%; ident 81.9 / 99.5% vs 65.3 / 92.6%; call-arg 49.1 / 88.9% vs
  33.4 / 82.5%; linetail-selector 22.1 / 41.4% vs 21.8 / 40.9%;
  unimported 29.0 / 97.6% vs 8.9 / 16.1%.

**Web: lesson tree** (`web/src/App.tsx`, `Toc.tsx`, `content/tour.ts`):
- **Routes:** `#/<chapter>/<n>` (1-based, the Tour's own numbering, so
  `/tour/flowcontrol/8` links map 1:1); unknown hashes fall back to the
  last page visited (localStorage `page`), else the first page.
  Back/forward work through the hash.
- **Lazy content:** the index (the tree with page titles, 5.9 KB raw)
  ships with the main bundle; each chapter is its own chunk
  (`import.meta.glob`), loaded on first visit, 1.6–6.9 KB gzip each
  (methods is the largest). The next chapter is fetched ahead on the last
  page of a chapter. A failed load offers a retry.
- **Lesson tree:** "☰ Lessons" (or `:toc` in vim, or a "lesson list" link
  in the text) opens a drawer: parts (the Tour's modules) → chapters
  (collapsible, the current one open) → pages; Escape or a click outside
  closes it.
- **Per-lesson code** is saved as before, now keyed by the program's path
  (`code:basics/packages.go`), so it survives upstream renumbering; saved
  when leaving a page and on unload. Pages without a program hide the
  editor (it stays mounted, so vim state and the worker are kept).
- **Shortcuts:** `Alt-←/→` now also work outside the editor;
  `:run`, `:format`, `:next`, `:prev`, `:reset` unchanged; `:toc` new.
  In-text "next page" links and "lesson list" links act in the app.
- **Checked in headless Chromium** (dev server): navigation by buttons,
  `Alt-→`, in-text links, vim `:next` / `:reset` / `:toc`; edited code
  kept across navigation and reload, not leaking to other pages; the tree
  image renders; Run on the playground; diagnostics on the deliberately
  broken `exported-names.go`; no horizontal scroll at 390 px; no console
  errors.
- **Size:** main JS 218 KB gzip -9 (213 KB before phase 6: +5 KB for the
  index, the tree and routing; the interim eager bundle of the first
  commit was 238 KB). Still above the 150 KB first-paint budget, as
  before this phase; splitting the editor out is phase 7's.

**Attribution page** (`#/about`, `web/src/About.tsx`, its own chunk with
the license text: 2.1 KB gzip; main JS +0.4 KB for the route and links): says plainly that this is an independent
project, not the official *A Tour of Go* and not affiliated with or
endorsed by Google or the Go project, and links the official tour; names
the source (module, version, directory) and its BSD 3-Clause license
(Copyright The Go Authors) with the full license text (x/website's
`LICENSE`, copied by the converter); lists our changes (each override's
reason from `index.json`, plus the general ones: links, layout, dropped
`//go:build OMIT` lines); credits the other third-party code (stdlib
docs, gopls's matcher, CodeMirror, vim, Solid). Reachable from the
header ("About") and the foot of the lesson tree. The site's name is our
own ("Go · Modernized Tour"); lesson pages never call it the official
Tour.

**Exercise checks** (`web/src/content/checks/<name>.go`, hand-written,
embedded into the chapter JSON by the converter; mapped to exercises in
`gencontent.checks`): every exercise of the Tour: Loops and Functions,
Slices (`pic`), Maps (`wc`), Fibonacci closure, Stringers, Errors,
Readers (`reader`), rot13Reader, Images (`pic`), Equivalent Binary
Trees (`tree`) and Web Crawler. Stringers and rot13Reader have no x/tour helper; the original
Tour only prints their output. Their checks test `String()` on five
addresses (also through `fmt`), and rot13 decoding of both cases,
non-letters left alone, 1-byte reads and an underlying reader that
returns its last bytes together with `io.EOF`
(`iotest.DataErrReader`).
- **Loops and Functions:** `Sqrt` within 1e-6 (relative) of `math.Sqrt`
  for ten values from 0.01 to 1e6, which the exercise's first version
  (ten fixed steps from 1) misses for large x; a 2 s limit catches loops
  that never stop.
- **Errors** follows the exercise text: `ErrNegativeSqrt(-2).Error()`
  must be `"cannot Sqrt negative number: -2"`, and `Sqrt` must return an
  `ErrNegativeSqrt` for negative input and the root with a nil error
  otherwise. The Tour's own `solutions/errors.go` returns `"Sqrt: negative
  number -2"`, which contradicts its text, so the test runs it with only
  that message changed (`solutionFixes`). The `fmt.Sprint(e)` trap the
  page warns about overflows the stack, which no check can recover from;
  the check prints what it is about to call first, so the output ends at
  a line pointing to the page's note (on the playground the program is
  killed, exit 137).
- **Fibonacci closure:** the first 30 values (0, 1, 1, 2, ...), and a
  second closure made after the first was used must start at 0 again,
  which catches state kept in package variables.
- **Web Crawler** crawls with the check's own `Fetcher` (the Tour's five
  URLs with their cycles, each fetch sleeping 50 ms) and requires: no URL
  fetched twice; all five fetched; at least two fetches overlapping;
  `Crawl` returns only when no fetch is running and none starts later
  (otherwise `main` exits before the crawl ends); and on a chain
  a → b → c → d, depth 2 fetches a and b only. A 3 s limit catches
  deadlocks. The playground's fake clock (sleeps return at once when
  every goroutine waits) keeps the overlap and the time limit working,
  as checked there.
- **How:** "Check ✓" (`Ctrl/⌘-Shift-Enter`, `:check`) sends the user's
  program to the playground with the check as a second file
  (`tourcheck.go`, the playground's txtar format). The check's `init`
  calls the user's functions, prints `ok` / `FAIL` lines and exits 0 or
  1, so `main` never runs; the playground returns the exit status, which
  is the verdict. A program that doesn't build with the check (a stub, a
  changed signature) shows the compiler's errors and the check's
  `// Needs:` line.
- **Why on the playground, not locally:** checking means running the
  user's code (`Walk` must send values in order on a channel, `Read`
  must fill buffers, `WordCount` must count), and programs already run
  there; a local interpreter is phase 7's Yaegi fallback. Comparing
  printed output instead would depend on what the user's `main` prints;
  the `init` hook tests the functions directly and needs nothing from
  `main`. The checks don't rely on x/tour's own printers (`wc.Test`
  stops at the first failure and prints `PASS`/`FAIL` without a
  status; `reader.Validate` prints to stderr), but test the same
  properties, more of them (empty input, tabs and newlines for
  `WordCount`; `tree.New(3)`, `Same` both ways; small buffers for
  `Read`), with timeouts for code that blocks.
- **Images** is the exception: the Tour's own solution puts the size in
  fields (`Image{256, 256}` in `main`), so the zero value can't be
  checked. Its check calls `main` itself with stdout captured and
  verifies that it shows a PNG of non-zero size. Slices shows the
  picture after passing.
- **Pictures:** `pic.Show` / `pic.ShowImage` print `IMAGE:<base64 PNG>`;
  the output panel renders those lines as images (for Run too).
- **Tests** (`gencontent/checks_test.go`, `go build` + run natively):
  each check passes the Tour's solution (copied from
  `_content/tour/solutions` into `testdata/solutions` by the converter),
  fails the exercise as given (it fails to build, or exits 1), and fails
  2–3 plausible wrong solutions each (rows and columns swapped, splitting
  on single spaces, `io.EOF` with data, pre-order walk, an image `main`
  never shows, ...). Checked in Chromium against the real playground:
  each stub fails with its `Needs` hint, each Tour solution passes,
  pictures render.
- **Size:** checks add 1–2 KB gzip to their chapter (methods, the
  largest chapter with five checks, 9.4 KB); main JS 219 KB gzip -9.

**Summary of sizes after phase 6:** main JS 219 KB gzip -9 (213 KB
before; still over the 150 KB first-paint budget, as before; phase 7
splits the editor out). Lesson content outside the main bundle: index
5.9 KB raw in the main bundle, chapters 1.6–9.4 KB gzip each, loaded on
demand; about page 2.1 KB; the tree image 14 KB. `make test` takes about
19 s from clean with an empty test cache here (go test: harness 6 s,
gencontent with the check builds 14 s, mostly the crawler's timing
cases, lsplite 8 s, in parallel).

**Left open:** every exercise has a check. (The Tour's
`solutions/http.go` belongs to an exercise that is no longer in the
Tour.) Solutions are
not shown, as in the original Tour (they sit in its source repository,
`_content/tour/solutions`, and its UI never links them); we copy eleven
of them only as test data for the checks. The lesson pages are English
only (the Tour's translations live in other repositories); Run/Check
need the playground (no offline run until phase 7).

### Phase 7: Offline and polish (done; Yaegi runner dropped)
Service worker; Yaegi WASM runner as fallback; progress in IndexedDB;
shortcut cheat sheet (`?`); configurable keymaps; mobile layout;
code splitting (main bundle is currently 219 KB compressed).

Completion documentation (moved from phase 5): attach `documentation`
(Markdown, as hover renders it) to the first ~10 completion items, only for
packages whose doc file is already loaded, so responses stay small and no
fetch is triggered (lsp-client has no `completionItem/resolve`). Test
through `Server.Handle`; check the response size and latency in WASM.
(Done, see below.)

**Code splitting** (first, since it changes what the service worker caches):
- **First paint is the main bundle alone**: Solid, the app shell, the
  lesson index, routing and the key bindings (`keys.ts`). 17.3 KB gzip -9
  with its CSS (was 219 KB). Lesson text and the lesson tree need nothing
  else but the chapter chunk.
- **The editor is a separate chunk** (`editor/editor.ts` + `codemirror`,
  142 KB): CodeMirror, lang-go (Lezer highlighting), basicSetup and the
  themes. The app starts fetching it at once and shows the program as
  plain text in its place until it arrives (same font, size and padding,
  so nothing moves). The color palettes moved to `editor/palettes.ts` so
  the app chrome doesn't pull CodeMirror in.
- **Vim** (`vim`, 37 KB) is fetched only when vim is on, in parallel with
  the editor when it was on at load. **The language-server client**
  (`lsp/lsp.ts` + `lsp-client`, 19 KB; it starts the worker) loads after the
  editor is up and is added through a compartment. Highlighting and vim
  never wait for it, nor for the worker.
- lsp-client's `languageServerExtensions()` is replaced by its parts
  (hover, signature help, diagnostics) minus its completion (ours) and its
  format/rename keys: format (`Shift-Alt-F`) and rename (`F2`) are app
  commands now, bound through the app's keymap (`keys.ts`, so they can be
  rebound), and do nothing until the LSP chunk is in.
- **Hover from the keyboard** (`lsp/hover.ts`): lsp-client's hover only
  answers the mouse, so the app command `hover` (`Alt-K`, rebindable; `K`
  in vim normal mode) asks for `textDocument/hover` at the cursor and shows
  the same tooltip, with the diagnostics under the cursor above the docs.
  Escape, an edit or a cursor move closes it.
- **Editor fixes** (after v1.1.0): the app's keys run from a keydown
  handler ahead of vim (on macOS vim read Alt-K as `k`; raising the keymap
  instead would put every keymap, Escape included, ahead of vim). Changing
  page starts a fresh undo history (`setText`; Reset stays undoable), which
  meant spelling out basicSetup with `history()` in a compartment. The
  active line is highlighted only with nothing selected (its background
  hid vim's visual selections), and the theme's selection colour beats
  drawSelection's base theme. Mouse hovers close on Escape and keyboard
  moves; yanks flash (`editor/extras.ts`); vim's command line follows the
  theme; the editor takes focus on load as it does on page changes.
- App shortcuts also work outside the editor (from the lesson text) for
  every command except format, rename and hover; `keys.ts` matches key presses
  the way CodeMirror names keys (`w3c-keyname`, now a direct dependency).
- **Size check:** `npm run build` ends with `scripts/sizes.mjs`, which
  prints every chunk's gzip -9 size and fails if first paint (the entry
  chunk, its static imports and CSS, from Vite's manifest) exceeds
  150 KB or the core WASM 2.5 MB. Chunks are named (`codemirror`, `vim`,
  `lsp-client`) by `codeSplitting` groups in `vite.config.ts`, which must
  not pull in dependencies: `w3c-keyname` is shared with the main bundle,
  and pulling it into `codemirror` made the main bundle import that chunk
  statically.
- Checked in headless Chromium (production build): lesson text at about
  0.2 s locally with the editor chunk delayed by 2 s (the program shows as
  text meanwhile), then highlighting, completion, `Shift-Alt-F`, `F2`,
  `Alt-→` from the lesson text, vim on; no console errors.

**Service worker** (`web/src/sw/`: `sw.ts`, built by `sw-plugin.ts`;
registered by `register.ts`):
- **Hand-written, no Workbox** (vite-plugin-pwa would add a dependency
  tree and a runtime for what is about 90 lines here). A Vite plugin runs
  after the build, lists every file in `dist`, strips types from `sw.ts`
  with Vite's own `transformWithOxc` and writes `dist/sw.js` with the list
  and a version: a hash of `sw.ts` and every file's name and content.
- **Precache everything** on install: the app shell, every lazy chunk
  (editor, vim, LSP client, all lesson chapters, about page), the core
  WASM, type data, import index, every package's docs, images: 63 files,
  10.7 MB raw, 3.0 MB gzip (the WASM is 2.3 MB of it). Considered: caching
  docs and chapters on first use only (saves ~0.3 MB gzip), rejected
  because "works offline after a first visit" would then mean only for
  what that visit happened to open; the extra is 10% of the WASM.
  Registration waits for the `load` event, so the precache never competes
  with first paint. The Yaegi runner (below) is the exception: listed as
  runtime-only, cached on first use, kept across versions while a build
  still lists it.
- **Fetch:** navigations get the cached `index.html` (routes are in the
  hash); other same-origin GETs come from this version's cache, then the
  runtime cache, then the network. `/api/compile` is a POST and never
  touched. Cache matches use `ignoreVary`: servers may send `Vary: Origin`
  (Vite's preview does) and module scripts carry an `Origin` header the
  precache requests didn't, which made every module a miss offline.
- **Updates:** a new build changes `sw.js`; the browser finds it on the
  next navigation (and the app asks every hour and when a tab is shown
  again, at most every 5 minutes). It installs next to the old worker and
  **waits**, so an open page keeps loading its own version's lazy chunks.
  The app then shows "A new version of the site is available. Reload";
  the button tells the waiting worker to `skipWaiting`, the page reloads
  on `controllerchange` (the program is saved on unload, as always), and
  the new worker deletes the old version's cache on activate. The first
  install shows "Ready to work offline." for a few seconds. No forced
  reloads.
- **Hosting:** `index.html` and `sw.js` must be served without long-term
  caching (`Cache-Control: no-cache`); `assets/` are content-hashed and
  can be immutable.
- An **"Offline" badge** shows in the header while `navigator.onLine` is
  false.
- Checked in headless Chromium (production build, `vite preview`): after
  the first visit and "Ready to work offline", with the context offline:
  reload, a chapter never opened before, the editor, diagnostics and hover
  with `fmt` docs (fetched by the worker through the service worker), vim
  turned on (its chunk), all work. Update: a rebuild while the page is
  open → "new version" notice; the old version still loads a chapter it
  hadn't loaded; Reload → new version controls the page, one cache left,
  the edited program kept.
- Size: main bundle +0.7 KB (18.0 KB first paint); `sw.js` 2.4 KB gzip.

**Completion item documentation** (`lsplite/complete.go`, `hover.go`):
- The first 10 items (`maxDocItems`) carry `documentation`: the **first
  paragraph** of the Markdown hover shows, at most 500 bytes cut at a word
  (`synopsis`; gopls also sends a synopsis by default). Same source as
  hover (`docFor`): the user's own doc comments, and other packages' doc
  files **only when already loaded**; a completion never waits for a fetch.
- So that docs are usually there: `Server.DocsPrefetch` lists the doc
  files of the packages the open documents import, plus builtin's, each
  once; the worker calls it after every `didOpen`/`didChange` (and after
  the type data arrives) and loads them in the background. Hover,
  signature help and completion requests wait for loads in flight (a few
  KB each; from the service worker cache after the first visit). Packages
  not imported yet (auto-import items) get no docs until imported.
- Tests through `Server.Handle`: no docs before the file loads, the
  prefetch list (builtin, fmt; once), the first item's synopsis after
  loading, nothing past item 10, user docs from the syntax tree; and the
  synopsis cutting (paragraphs, words, UTF-8).
- **Cost** (`BenchmarkComplete`, WASM under Node, didChange + completion):
  `strings.▮` 1.36 ms with docs vs 1.52 ms without (noise), response 11.1
  KB vs 9.0 KB; a typed prefix in a Tour-sized program 4.07 vs 3.94 ms,
  0.9 vs 0.5 KB. Core WASM +5 KB gzip (2.33 MB).
- Editor: CodeMirror shows the selected item's docs beside the list
  (checked in Chromium: `fmt.Pri` → Print's first paragraph; fmt,
  math/rand and builtin docs fetched right after the page opened).

**Progress** (`web/src/progress.ts`, IndexedDB database `go-modern-tour`,
store `progress`):
- One record per page, `{visited, passed}` (first-time timestamps), keyed
  by chapter and page **title** (`basics/Packages`), not number, so marks
  stay on the right page if upstream renumbers a chapter.
- Read into a Solid signal once at startup (about 100 small records);
  marks update the signal at once and IndexedDB in the background, merging
  with the stored record (earlier timestamps win), so a mark made before
  the startup read finished can't erase a stored one. Without IndexedDB
  (blocked storage) progress lasts for the session.
- A page is visited when shown; an exercise is passed when its check
  exits 0 with no build errors.
- **Lesson tree:** a dot after visited pages, an "exercise" tag on
  exercise pages (the Tour titles them "Exercise: ..."; the index has no
  other marker and changing the converter's output for this wasn't worth
  a content regeneration), "✓ passed" on passed ones, and "n / m" visited
  per chapter (green when complete). The toolbar shows "✓ Passed" on an
  exercise passed before.
- **Decision: saved code stays in localStorage** (not migrated): it is
  read synchronously when a page opens, so the editor never shows the
  original program first and then swaps; it is small (93 programs of a few
  KB at most). Progress has no such constraint and goes to IndexedDB, as
  planned.
- Checked in Chromium (production build, real playground): three pages
  visited and the Stringers check passed (Tour solution) → marks in the
  tree and "✓ Passed", kept across reload; the records in IndexedDB.
- Size: first paint 18.8 KB (+0.8 KB).

**Shortcut sheet and configurable keymaps** (`web/src/Shortcuts.tsx`,
its own chunk, 1.6 KB; `keys.ts`; first paint 19.8 KB after it):
- Opens on `?` outside the editor (inside, `?` is a character, and vim's
  search backward), the ⌨ button in the header, `:keys` in vim, or a key
  bound to "Keyboard shortcuts" (none by default). Escape or a click
  outside closes it.
- Lists the app commands (run, check, format, rename, next, prev, lesson
  list, reset, the sheet itself) with their keys and vim ex commands, then
  the fixed keys (complete, signature help, comment, search, Tab).
- **Rebinding:** "+ Add" records the next key press (with modifiers; a
  lone modifier waits); × removes a binding; "Restore defaults". A binding
  must use Ctrl, Alt or Meta, or be a function key, so it can't get in the
  way of typing; a key already bound to another command moves to the new
  one, with a note. Several keys per command are allowed.
- **Storage:** localStorage `keys`, only what differs from the defaults,
  so changed defaults reach users who never touched that command. The
  editor applies changes at once (a compartment); the same bindings work
  outside the editor (`commandFor`), except format and rename.
- Signature help, completion and CodeMirror's own keys stay fixed: they
  are editor keys with conventional bindings, and lsp-client binds
  signature help itself.
- The Run, Check and Reset buttons show their current keys as tooltips.
- Checked in Chromium: `?` opens it; `r` refused with the reason; `Alt-R`
  added to Run; `Alt-→` moved from Next to Run with a note; `Ctrl-Enter`
  removed and no longer runs; `Alt-R` runs, also after reload; `:keys`
  opens it in vim; Restore defaults clears the stored entry.

**Mobile layout** (≤ 760 px wide, `styles.css`):
- **One pane at a time:** "Lesson | Code" tabs in the header (only on
  pages with a program); the lesson pane is full height with the pager
  and a "Code ›" button; the code pane is the editor, the toolbar and the
  output (hidden while empty, at most 40% of the height). Run and Check
  switch to the code pane; a new page opens on the lesson. Before, the
  lesson was squeezed into 35% of the height above the editor.
- **Header:** "☰" without its label, no brand or breadcrumb; the
  shortcuts button, About, Vim and the color scheme move into a ⚙ menu.
  The header used to overflow at 390 px (the page laid out 441 px wide).
- Touch targets in the header, toolbar and pager are at least 38 px
  high; `100dvh` so mobile browser bars don't hide the toolbar.
- **No unasked focus on touch screens:** changing page focused the
  editor, which opened the on-screen keyboard on every page; it now does
  so only with a fine pointer (`(pointer: fine)`).
- Wide screens are unchanged (side by side, settings inline).
- Checked in Chromium emulating an iPhone 13 (390 × 844): no horizontal
  scroll on lesson, code, menu, shortcut sheet and lesson tree; tabs,
  Run → output, menu → shortcut sheet; editor not focused on page change.

**Yaegi runner: dropped.** Measured: Yaegi v0.16.3 with its standard
library symbols (`stdlib.Symbols`) builds to **39.5 MB of WASM, 8.3 MB
gzip -9**: 3.6× the language server, for a fallback only used offline.
A symbol table limited to the Tour's packages (`yaegi extract`) would be
smaller but still several MB, and Yaegi could not run what the exercise
checks rely on anyway (a second file whose `init` runs first and calls
`os.Exit`, which would kill the WASM instance, and the playground's fake
clock for the timing checks). Decision (with the project owner): Run and
Check stay on the playground, which is reachable in normal use. Offline,
they fail with a plain message: "Can't reach the Go Playground: running
programs and exercise checks need a network connection. Lessons, the
editor and its language features keep working offline." (also when the
network is down without the browser noticing), and the header's
"Offline" badge says so in its tooltip. The service worker keeps its
runtime-only file list (empty now) for a large optional download later.

**Summary of phase 7 sizes (gzip -9):** first paint 20.5 KB (was 219 KB;
budget 150 KB, enforced by `npm run build`); lazy: editor (CodeMirror)
142 KB, vim 37 KB, LSP client 19 KB, shortcut sheet 1.6 KB; core WASM
2.33 MB (+5 KB for completion docs); `sw.js` 2.4 KB; everything the
service worker precaches 3.0 MB (10.7 MB raw).

**Left open:** an offline runner (above); signature-help and completion
keys aren't configurable; the lesson tree marks exercises by their "Exercise:"
title rather than a field in the index; progress isn't exported or synced
across devices.

### Deployment (done)

Production at https://gotour.gbrzeczek.dev, on the server and Cloudflare
Tunnel splittr uses, deployed the same way (version tag → GitHub Actions →
ghcr.io → Tailscale SSH → `docker compose`). Runbook: `docs/DEPLOY.md`.

- **Static app:** Caddy 2.11 serving `web/dist`, compressed at build time
  (brotli 11 + gzip 9: 10.2 MB raw, 2.1 MB brotli); `assets/` immutable,
  `index.html`, `sw.js` and `tour/` `no-cache`. Caddy 2.10.2 answers 206 for
  precompressed files, hence the pin.
- **`/api/compile`:** golang/playground at a pinned commit, self-hosted
  rather than proxied to play.golang.org (which asks third parties to
  contact the Go team first). Three images: the frontend (`go build` with
  go1.24.7, the editor's toolchain, checked by `make deploy-check`), the
  sandbox orchestrator, and the gVisor environment programs run in.
  Upstream builds Go from source only because its deploys run before Go
  release binaries exist; the faketime runtime is a stock build tag, so the
  official `golang` image is enough (image builds take minutes, not 20).
- **No internet for compiling:** `golang.org/x/tour` is baked into a
  `file://` module proxy together with its sum.golang.org proof (signed tree
  head, tiles, lookup), so `go build -mod=mod` verifies go.sum offline.
  Other modules fail to resolve, as in the editor.
- **Hardening patch** (`deploy/playground/sandbox-hardening.patch`):
  programs run with 1 CPU, UID 1000, a read-only root, no capabilities and
  `no-new-privileges`, on top of upstream's gVisor, no network, 100 MB and
  5 s; the orchestrator checks for the gVisor image instead of pulling it.
- **Tested** in Docker with gVisor: Run, Check (failing stub), offline
  reload in Chromium through Caddy; hostile programs (network, writes,
  infinite loop, memory and thread bombs) contained.

## Budgets

| Thing | Budget |
|---|---|
| Main JS (compressed) | ≤ 150 KB for first paint; editor extras lazy (20.5 KB after phase 7; editor 142 KB, vim 37 KB, LSP client 19 KB, all lazy; checked by `npm run build`) |
| Core analysis WASM (compressed) | ≤ 2.5 MB (2.14 MB after phase 2, 2.22 MB after phase 4, 2.31 MB after phase 5, 2.33 MB with completion docs; gzip -9) |
| Lesson content (compressed) | index in the main bundle (5.9 KB raw); chapters 1.6–9.4 KB each, loaded on first visit |
| Data next to the WASM (compressed) | type data 124 KB, auto-import index 9 KB (fetched after the WASM, never blocking it); docs per package on first use (fmt 8 KB; 240 KB for all 58) |
| Diagnostics after a keystroke | ≤ 50 ms (debounced; 2.8 ms after phase 2) |
| Completion response | ≤ 30 ms p95 (≈ 1–3 ms in WASM after phase 4) |
| Hover, signature help, rename | ≤ 30 ms (WASM after phase 5: hover 0.2 ms, signature help 5.8 ms on an unfinished line, rename 2.9 ms) |
| Editor usable while WASM loads | always: highlighting and vim never wait for the worker |

## Risks

| Risk | Mitigation |
|---|---|
| Mid-edit completion feels clunky | Harness first; layered recovery; gopls as oracle |
| WASM size and cold start on phones | Lazy data, service worker cache, compression; TinyGo only if it builds go/types reliably |
| Drift from new Go releases | Toolchain pinned in `go.mod`; regenerate data in CI; harness catches regressions |
| Behavior differs from editors with gopls | Compare against the gopls oracle; document known gaps |
| Playground availability, abuse | Self-hosted golang/playground: gVisor per program, internal networks without internet, CPU/memory caps, Cloudflare rate limit (docs/DEPLOY.md); offline, Run says it needs the network (Yaegi measured and dropped, phase 7) |
| Sandbox escape reaching other services on the host | The orchestrator holds the Docker socket; only `play` can reach it and it runs nothing itself. Move it to its own VM if the host gets more sensitive (docs/DEPLOY.md) |
