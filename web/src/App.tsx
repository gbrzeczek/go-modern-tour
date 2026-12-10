import { createEffect, createResource, createSignal, For, lazy, onCleanup, onMount, Show } from "solid-js";
import { chapterEntry, loadChapter, pageHash, pageIndex, pages, parsePageHash, partOf, type PageRef } from "./content/tour";
import { Toc } from "./Toc";
import type { TourEditor } from "./editor/editor";
import { chromeVars, palettes } from "./editor/palettes";
import { commandFor, display, isLspCommand, loadKeys, saveKeys, type AppCommand, type LspCommand } from "./keys";
import { loadProgress, markPassed, markVisited, progress, progressKey } from "./progress";
import { registerServiceWorker } from "./sw/register";
import { runOnPlayground, splitImages, type RunEvent } from "./runner";

const store = {
  get: <T,>(k: string, d: T): T => {
    try {
      const v = localStorage.getItem(k);
      return v === null ? d : (JSON.parse(v) as T);
    } catch {
      return d;
    }
  },
  set: (k: string, v: unknown) => {
    try {
      localStorage.setItem(k, JSON.stringify(v));
    } catch {
      /* storage full or blocked: code is not kept */
    }
  },
  remove: (k: string) => {
    try {
      localStorage.removeItem(k);
    } catch {
      /* ignore */
    }
  },
};

// Saved code is keyed by the program's path ("basics/packages.go"), so it
// survives pages being renumbered upstream.
const codeKey = (file: string) => `code:${file}`;

const ABOUT = "#/about";
const About = lazy(() => import("./About"));
const Shortcuts = lazy(() => import("./Shortcuts"));

// The editor and its CodeMirror dependencies are a separate chunk, fetched
// at once but not needed for first paint (lesson text and tree); the
// program shows as plain text until it arrives. Vim, when on, is fetched
// alongside; the language-server chunk after the editor is up.
const editorChunk = import("./editor/editor");
if (store.get("vim", false)) import("@replit/codemirror-vim");

// Focusing the editor on a touch screen opens the on-screen keyboard: only
// do it unasked with a mouse or trackpad.
const finePointer = () => matchMedia("(pointer: fine)").matches;

function initialPage(): PageRef {
  return parsePageHash(location.hash) ?? parsePageHash(store.get("page", "")) ?? pages[0];
}

export function App() {
  const [ref, setRef] = createSignal<PageRef>(initialPage());
  const [about, setAbout] = createSignal(location.hash === ABOUT);
  const [tocOpen, setTocOpen] = createSignal(false);
  const [vimOn, setVimOn] = createSignal(store.get("vim", false));
  const [theme, setTheme] = createSignal(store.get("theme", "Tokyo Night"));
  const [output, setOutput] = createSignal<RunEvent[]>([]);
  const [errors, setErrors] = createSignal("");
  const [running, setRunning] = createSignal<"" | "run" | "check">("");
  const [verdict, setVerdict] = createSignal<{ ok: boolean; text: string } | undefined>();

  const [chapter, { refetch }] = createResource(() => ref().chapter, loadChapter);
  const page = () => {
    const c = chapter();
    return c && c.id === ref().chapter ? c.pages[ref().n - 1] : undefined;
  };
  const position = () => pageIndex(ref());
  const hasCode = () => !about() && !!page()?.file;
  const pageKey = () => progressKey(ref().chapter, chapterEntry(ref().chapter)!.pages[ref().n - 1]);

  const [keys, setKeys] = createSignal(loadKeys());
  const [helpOpen, setHelpOpen] = createSignal(false);
  const [menuOpen, setMenuOpen] = createSignal(false);
  // Narrow screens: which pane shows (CSS ignores it on wide ones).
  const [pane, setPane] = createSignal<"lesson" | "code">("lesson");
  const keyHint = (cmd: AppCommand) => (keys()[cmd].length ? ` (${keys()[cmd].map(display).join(", ")})` : "");
  const [online, setOnline] = createSignal(navigator.onLine);
  // A message at the foot of the window (offline ready, update available).
  const [notice, setNotice] = createSignal<{ text: string; action?: { label: string; run: () => void } }>();

  let editorEl!: HTMLDivElement;
  let placeholderEl: HTMLPreElement | undefined;
  let editor: TourEditor | undefined;
  // The program while the editor chunk loads (shown as plain text).
  const [draft, setDraft] = createSignal("");
  const [editorReady, setEditorReady] = createSignal(false);
  const editorText = () => (editor ? editor.text : draft());
  // keepHistory: the change can be undone (Reset); a page change can't.
  const setEditorText = (t: string, keepHistory = false) => (editor ? editor.setText(t, keepHistory) : setDraft(t));
  let runAbort: AbortController | undefined;
  let shownFile: string | undefined; // the program in the editor

  const saveCode = () => shownFile && store.set(codeKey(shownFile), editorText());

  const goTo = (r: PageRef | undefined) => {
    if (r) location.hash = pageHash(r);
  };
  // From the about page, next/prev return to the lesson.
  const next = () => goTo(about() ? ref() : pages[position() + 1]);
  const prev = () => goTo(about() ? ref() : pages[position() - 1]);
  const toggleToc = () => setTocOpen((o) => !o);

  // Runs the program; with check, the page's exercise check goes along as a
  // second file whose init tests the program and exits 0 (pass) or 1.
  const execute = async (mode: "run" | "check") => {
    const chk = page()?.check;
    const key = pageKey();
    if (!shownFile || (mode === "check" && !chk)) return;
    runAbort?.abort();
    setPane("code"); // narrow screens: show the output
    const abort = (runAbort = new AbortController());
    setRunning(mode);
    setOutput([]);
    setErrors("");
    setVerdict(undefined);
    try {
      const extra: Record<string, string> = mode === "check" && chk ? { "tourcheck.go": chk.src } : {};
      const res = await runOnPlayground(editorText(), abort.signal, extra);
      setErrors(res.errors);
      // Replay events with their recorded delays (capped) so goroutine output feels live.
      for (const ev of res.events) {
        if (ev.delay) await new Promise((r) => setTimeout(r, Math.min(ev.delay / 1e6, 2000)));
        if (abort.signal.aborted) return;
        setOutput((o) => [...o, ev]);
      }
      if (mode === "check" && chk) {
        const needs = /^\/\/ Needs: (.*)$/m.exec(chk.src)?.[1];
        setVerdict(
          res.errors
            ? { ok: false, text: `Your program doesn't build with the check.${needs ? ` The check needs: ${needs}.` : ""}` }
            : res.status === 0
              ? { ok: true, text: "Check passed." }
              : { ok: false, text: `Check failed (exit status ${res.status}).` },
        );
        if (!res.errors && res.status === 0) markPassed(key);
      }
    } catch (e) {
      if ((e as Error).name === "AbortError") return;
      // fetch rejects (TypeError) when the network is down; HTTP errors don't.
      setErrors(
        !navigator.onLine || e instanceof TypeError
          ? "Can't reach the Go Playground: running programs and exercise checks need a network connection. Lessons, the editor and its language features keep working offline."
          : String(e),
      );
    } finally {
      if (runAbort === abort) setRunning("");
    }
  };
  const run = () => execute("run");
  const check = () => execute("check");

  // Output with consecutive same-stream events joined, so an image line
  // split across events still decodes.
  const outputParts = () => {
    const joined: RunEvent[] = [];
    for (const ev of output()) {
      const last = joined[joined.length - 1];
      if (last && last.kind === ev.kind) last.message += ev.message;
      else joined.push({ ...ev });
    }
    return joined.flatMap(splitImages);
  };

  const reset = () => {
    const p = page();
    if (!p?.file) return;
    store.remove(codeKey(p.file));
    setEditorText(p.code ?? "", true);
  };

  const actions: Record<Exclude<AppCommand, LspCommand>, () => void> = {
    run,
    check,
    next,
    prev,
    reset,
    toc: toggleToc,
    help: () => setHelpOpen((o) => !o),
  };

  onMount(() => {
    loadProgress();
    registerServiceWorker({
      offlineReady: () => {
        setNotice({ text: "Ready to work offline." });
        setTimeout(() => setNotice((n) => (n?.action ? n : undefined)), 6000);
      },
      updateReady: (apply) =>
        setNotice({ text: "A new version of the site is available.", action: { label: "Reload", run: apply } }), // beforeunload saves the code
    });
    const onOnline = () => setOnline(navigator.onLine);
    window.addEventListener("online", onOnline);
    window.addEventListener("offline", onOnline);
    onCleanup(() => (window.removeEventListener("online", onOnline), window.removeEventListener("offline", onOnline)));
    editorChunk.then(({ TourEditor }) => {
      // Focus it as page changes do, unless the user is elsewhere already.
      const active = document.activeElement;
      const idle = !active || active === document.body || active === placeholderEl;
      editor = new TourEditor(editorEl, actions, { vim: vimOn(), theme: theme(), keys: keys(), doc: draft() });
      setEditorReady(true);
      if (active === placeholderEl || (idle && hasCode() && !tocOpen() && finePointer())) editor.focus();
      import("./lsp/lsp").then(({ lspExtension }) => {
        const lsp = lspExtension();
        editor!.attachLSP(lsp.extension, lsp.actions);
      });
    });
    if (!about() && location.hash !== pageHash(ref())) history.replaceState(null, "", pageHash(ref()));
    const onHash = () => {
      setAbout(location.hash === ABOUT);
      if (about()) return;
      const r = parsePageHash(location.hash);
      if (r) setRef(r);
      else history.replaceState(null, "", pageHash(ref()));
    };
    // App shortcuts outside the editor (its own keymap handles them inside).
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && tocOpen()) return setTocOpen(false);
      const t = e.target as HTMLElement;
      if (e.defaultPrevented || helpOpen() || t.closest?.(".cm-editor, input, select, textarea")) return;
      if (e.key === "?" && !e.ctrlKey && !e.metaKey && !e.altKey) return (e.preventDefault(), setHelpOpen(true));
      const cmd = commandFor(keys(), e);
      if (cmd && !isLspCommand(cmd)) (e.preventDefault(), actions[cmd]());
    };
    window.addEventListener("hashchange", onHash);
    window.addEventListener("keydown", onKey);
    window.addEventListener("beforeunload", saveCode);
    onCleanup(() => {
      window.removeEventListener("hashchange", onHash);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("beforeunload", saveCode);
    });
  });

  // Leaving a page: keep its program. Arriving: show the saved or original one.
  createEffect(() => {
    const r = ref();
    const p = page();
    if (!p) return;
    store.set("page", pageHash(r));
    if (!about()) markVisited(pageKey());
    document.title = about() ? "About · Go Modernized Tour" : `${p.title} · Go Modernized Tour`;
    if (p.file !== shownFile) {
      saveCode();
      runAbort?.abort();
      setRunning("");
      setOutput([]);
      setErrors("");
      setVerdict(undefined);
      shownFile = p.file;
      if (p.file) {
        setEditorText(store.get(codeKey(p.file), p.code ?? ""));
        if (!tocOpen() && finePointer()) editor?.focus();
        setPane("lesson");
      }
    }
    // Last page of a chapter: fetch the next chapter ahead.
    const after = pages[pageIndex(r) + 1];
    if (after && after.chapter !== r.chapter) loadChapter(after.chapter).catch(() => {});
  });
  createEffect(() => (store.set("vim", vimOn()), editor?.setVim(vimOn())));
  createEffect(() => (saveKeys(keys()), editor?.setKeys(keys())));
  createEffect(() => {
    store.set("theme", theme());
    editor?.setTheme(theme());
    for (const [k, v] of Object.entries(chromeVars(theme()))) document.documentElement.style.setProperty(k, v);
  });

  // Links in lesson text: data-action="next" / "toc"; others are plain links.
  const onArticleClick = (e: MouseEvent) => {
    const a = (e.target as Element).closest?.("a[data-action]");
    if (!a) return;
    e.preventDefault();
    if (a.getAttribute("data-action") === "next") next();
    else setTocOpen(true);
  };

  const entry = () => chapterEntry(ref().chapter)!;
  const crumb = () => {
    const part = partOf(ref().chapter)?.title;
    const title = entry().title.replace(/\.$/, "");
    return part && part !== title ? `${part} › ${title}` : title;
  };
  const neighbour = (d: number) => {
    const r = pages[position() + d];
    return r && chapterEntry(r.chapter)!.pages[r.n - 1];
  };

  return (
    <div class="app">
      <header>
        <button class="toc-button" onClick={toggleToc} aria-expanded={tocOpen()} title="Lessons (:toc in vim)" aria-label="Lessons">
          ☰<span class="wide-only"> Lessons</span>
        </button>
        <span class="brand">Go · Modernized Tour</span>
        <span class="crumb">{crumb()}</span>
        {/* Narrow screens show one pane at a time. */}
        <Show when={hasCode()}>
          <div class="pane-tabs" role="tablist" aria-label="Show">
            <button role="tab" aria-selected={pane() === "lesson"} onClick={() => setPane("lesson")}>
              Lesson
            </button>
            <button role="tab" aria-selected={pane() === "code"} onClick={() => setPane("code")}>
              Code
            </button>
          </div>
        </Show>
        <span class="spacer" />
        <Show when={!online()}>
          <span class="offline" title="No network: lessons and the editor work from the cache; Run and Check need the Go Playground">Offline</span>
        </Show>
        <button class="menu-button" aria-expanded={menuOpen()} aria-label="Settings" onClick={() => setMenuOpen((o) => !o)}>
          ⚙
        </button>
        <div class="settings" classList={{ open: menuOpen() }} onClick={(e) => (e.target as Element).closest("a, button") && setMenuOpen(false)}>
          <button class="keys-button" onClick={() => setHelpOpen(true)} title="Keyboard shortcuts (?)" aria-label="Keyboard shortcuts">
            ⌨<span class="narrow-only"> Keyboard shortcuts</span>
          </button>
          <a class="about-link" href={ABOUT}>About</a>
          <label>
            <input type="checkbox" checked={vimOn()} onChange={(e) => setVimOn(e.currentTarget.checked)} /> Vim
          </label>
          <select value={theme()} onChange={(e) => setTheme(e.currentTarget.value)} aria-label="Color scheme">
            <For each={Object.keys(palettes)}>{(name) => <option>{name}</option>}</For>
          </select>
        </div>
      </header>
      <main classList={{ "no-code": !hasCode(), "pane-code": hasCode() && pane() === "code" }}>
        <article onClick={onArticleClick}>
          <Show when={!about()} fallback={<About />}>
            <Show
              when={page()}
              fallback={
                <Show when={chapter.error} fallback={<p class="muted">Loading…</p>}>
                  <p>
                    This chapter could not be loaded. <button onClick={() => refetch()}>Retry</button>
                  </p>
                </Show>
              }
            >
              {(p) => (
                <>
                  <p class="page-of">
                    {entry().title.replace(/\.$/, "")} · {ref().n} / {entry().pages.length}
                  </p>
                  <h1>{p().title}</h1>
                  <div class="lesson" innerHTML={p().html} />
                </>
              )}
            </Show>
            <nav class="pager">
              <button disabled={position() <= 0} onClick={prev} title={neighbour(-1) ? `Previous: ${neighbour(-1)}` : undefined}>
                ← Prev
              </button>
              <span>
                {position() + 1} / {pages.length}
              </span>
              <Show when={hasCode()}>
                <button class="narrow-only" onClick={() => setPane("code")}>
                  Code ›
                </button>
              </Show>
              <button
                disabled={position() >= pages.length - 1}
                onClick={next}
                title={neighbour(1) ? `Next: ${neighbour(1)}` : undefined}
              >
                Next →
              </button>
            </nav>
          </Show>
        </article>
        <section class="work" aria-hidden={!page()?.file}>
          <div class="editor">
            <div class="cm-host" ref={editorEl} />
            <Show when={!editorReady()}>
              <pre class="code-placeholder" ref={placeholderEl} tabIndex={0} aria-label="Program (the editor is loading)">
                {draft()}
              </pre>
            </Show>
          </div>
          <div class="toolbar">
            <button onClick={run} disabled={!!running()} title={`Run on the Go Playground${keyHint("run")}`}>
              {running() === "run" ? "Running…" : "Run ▶"}
            </button>
            <Show when={page()?.check}>
              <button onClick={check} disabled={!!running()} title={`Run the exercise check on the playground${keyHint("check")}`}>
                {running() === "check" ? "Checking…" : "Check ✓"}
              </button>
            </Show>
            <button onClick={reset} title={`Back to the lesson's program${keyHint("reset")}`}>Reset</button>
            <Show when={page()?.check && progress()[pageKey()]?.passed}>
              <span class="passed-note" title="You passed this exercise's check before">✓ Passed</span>
            </Show>
          </div>
          <pre class="output" aria-live="polite">
            <Show when={verdict()}>
              {(v) => <div class={v().ok ? "verdict pass" : "verdict fail"}>{v().ok ? "✓ " : "✗ "}{v().text}</div>}
            </Show>
            <Show when={errors()}><span class="err">{errors()}</span></Show>
            <For each={outputParts()}>
              {(part) =>
                part.kind === "image" ? (
                  <img class="pic" src={part.src} alt="Image printed by the program" />
                ) : (
                  <span class={part.kind === "stderr" ? "err" : ""}>{part.text}</span>
                )
              }
            </For>
          </pre>
        </section>
      </main>
      <Show when={notice()}>
        {(n) => (
          <div class="notice" role="status">
            {n().text}
            <Show when={n().action}>{(a) => <button onClick={() => a().run()}>{a().label}</button>}</Show>
            <button class="close" aria-label="Dismiss" onClick={() => setNotice(undefined)}>✕</button>
          </div>
        )}
      </Show>
      <Show when={helpOpen()}>
        <Shortcuts
          keys={keys()}
          onChange={setKeys}
          onClose={() => {
            setHelpOpen(false);
            if (page()?.file) editor?.focus();
          }}
        />
      </Show>
      <Show when={tocOpen()}>
        <Toc current={ref()} onClose={() => setTocOpen(false)} />
      </Show>
    </div>
  );
}
