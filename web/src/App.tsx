import { createEffect, createResource, createSignal, For, lazy, onCleanup, onMount, Show } from "solid-js";
import { chapterEntry, loadChapter, pageHash, pageIndex, pages, parsePageHash, partOf, type PageRef } from "./content/tour";
import { Toc } from "./Toc";
import { TourEditor } from "./editor/editor";
import { chromeVars, palettes } from "./editor/themes";
import { createLSPClient } from "./lsp/client";
import { runOnPlayground, type RunEvent } from "./runner";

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
  const [running, setRunning] = createSignal(false);

  const [chapter, { refetch }] = createResource(() => ref().chapter, loadChapter);
  const page = () => {
    const c = chapter();
    return c && c.id === ref().chapter ? c.pages[ref().n - 1] : undefined;
  };
  const position = () => pageIndex(ref());

  let editorEl!: HTMLDivElement;
  let editor!: TourEditor;
  let runAbort: AbortController | undefined;
  let shownFile: string | undefined; // the program in the editor

  const saveCode = () => shownFile && store.set(codeKey(shownFile), editor.text);

  const goTo = (r: PageRef | undefined) => {
    if (r) location.hash = pageHash(r);
  };
  // From the about page, next/prev return to the lesson.
  const next = () => goTo(about() ? ref() : pages[position() + 1]);
  const prev = () => goTo(about() ? ref() : pages[position() - 1]);
  const toggleToc = () => setTocOpen((o) => !o);

  const run = async () => {
    if (!shownFile) return;
    runAbort?.abort();
    const abort = (runAbort = new AbortController());
    setRunning(true);
    setOutput([]);
    setErrors("");
    try {
      const res = await runOnPlayground(editor.text, abort.signal);
      setErrors(res.errors);
      // Replay events with their recorded delays (capped) so goroutine output feels live.
      for (const ev of res.events) {
        if (ev.delay) await new Promise((r) => setTimeout(r, Math.min(ev.delay / 1e6, 2000)));
        if (abort.signal.aborted) return;
        setOutput((o) => [...o, ev]);
      }
    } catch (e) {
      if ((e as Error).name !== "AbortError") setErrors(String(e));
    } finally {
      if (runAbort === abort) setRunning(false);
    }
  };

  const reset = () => {
    const p = page();
    if (!p?.file) return;
    store.remove(codeKey(p.file));
    editor.setText(p.code ?? "");
  };

  onMount(() => {
    editor = new TourEditor(editorEl, createLSPClient(), { run, next, prev, reset, toc: toggleToc }, {
      vim: vimOn(),
      theme: theme(),
    });
    if (!about() && location.hash !== pageHash(ref())) history.replaceState(null, "", pageHash(ref()));
    const onHash = () => {
      setAbout(location.hash === ABOUT);
      if (about()) return;
      const r = parsePageHash(location.hash);
      if (r) setRef(r);
      else history.replaceState(null, "", pageHash(ref()));
    };
    // Alt-←/→ outside the editor (the editor's own keymap handles them inside).
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && tocOpen()) return setTocOpen(false);
      if (e.defaultPrevented || !e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      if (e.key === "ArrowRight") (e.preventDefault(), next());
      else if (e.key === "ArrowLeft") (e.preventDefault(), prev());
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
    document.title = about() ? "About · Go Modernized Tour" : `${p.title} · Go Modernized Tour`;
    if (p.file !== shownFile) {
      saveCode();
      runAbort?.abort();
      setRunning(false);
      setOutput([]);
      setErrors("");
      shownFile = p.file;
      if (p.file) {
        editor.setText(store.get(codeKey(p.file), p.code ?? ""));
        if (!tocOpen()) editor.focus();
      }
    }
    // Last page of a chapter: fetch the next chapter ahead.
    const after = pages[pageIndex(r) + 1];
    if (after && after.chapter !== r.chapter) loadChapter(after.chapter).catch(() => {});
  });
  createEffect(() => (store.set("vim", vimOn()), editor.setVim(vimOn())));
  createEffect(() => {
    store.set("theme", theme());
    editor.setTheme(theme());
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
        <button class="toc-button" onClick={toggleToc} aria-expanded={tocOpen()} title="Lessons (:toc in vim)">
          ☰ Lessons
        </button>
        <span class="brand">Go · Modernized Tour</span>
        <span class="crumb">{crumb()}</span>
        <span class="spacer" />
        <a class="about-link" href={ABOUT}>About</a>
        <label>
          <input type="checkbox" checked={vimOn()} onChange={(e) => setVimOn(e.currentTarget.checked)} /> Vim
        </label>
        <select value={theme()} onChange={(e) => setTheme(e.currentTarget.value)} aria-label="Color scheme">
          <For each={Object.keys(palettes)}>{(name) => <option>{name}</option>}</For>
        </select>
      </header>
      <main classList={{ "no-code": about() || (!!page() && !page()!.file) }}>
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
          <div class="editor" ref={editorEl} />
          <div class="toolbar">
            <button onClick={run} disabled={running()}>{running() ? "Running…" : "Run ▶"}</button>
            <button onClick={reset}>Reset</button>
          </div>
          <pre class="output">
            <Show when={errors()}><span class="err">{errors()}</span></Show>
            <For each={output()}>{(ev) => <span class={ev.kind === "stderr" ? "err" : ""}>{ev.message}</span>}</For>
          </pre>
        </section>
      </main>
      <Show when={tocOpen()}>
        <Toc current={ref()} onClose={() => setTocOpen(false)} />
      </Show>
    </div>
  );
}
