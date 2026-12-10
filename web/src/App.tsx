import { createEffect, createSignal, For, onMount, Show } from "solid-js";
import { lessons } from "./content/lessons";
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
  set: (k: string, v: unknown) => localStorage.setItem(k, JSON.stringify(v)),
};

export function App() {
  const [index, setIndex] = createSignal(store.get("lesson", 0));
  const [vimOn, setVimOn] = createSignal(store.get("vim", false));
  const [theme, setTheme] = createSignal(store.get("theme", "Tokyo Night"));
  const [output, setOutput] = createSignal<RunEvent[]>([]);
  const [errors, setErrors] = createSignal("");
  const [running, setRunning] = createSignal(false);

  let editorEl!: HTMLDivElement;
  let editor!: TourEditor;
  let runAbort: AbortController | undefined;

  const lesson = () => lessons[index()];
  const codeKey = (i: number) => `code:${lessons[i].id}`;

  const go = (i: number) => {
    if (i < 0 || i >= lessons.length) return;
    store.set(codeKey(index()), editor.text);
    setIndex(i);
  };

  const run = async () => {
    runAbort?.abort();
    runAbort = new AbortController();
    setRunning(true);
    setOutput([]);
    setErrors("");
    try {
      const res = await runOnPlayground(editor.text, runAbort.signal);
      setErrors(res.errors);
      // Replay events with their recorded delays (capped) so goroutine output feels live.
      for (const ev of res.events) {
        if (ev.delay) await new Promise((r) => setTimeout(r, Math.min(ev.delay / 1e6, 2000)));
        if (runAbort.signal.aborted) return;
        setOutput((o) => [...o, ev]);
      }
    } catch (e) {
      if ((e as Error).name !== "AbortError") setErrors(String(e));
    } finally {
      setRunning(false);
    }
  };

  const reset = () => {
    localStorage.removeItem(codeKey(index()));
    editor.setText(lesson().code);
  };

  onMount(() => {
    editor = new TourEditor(editorEl, createLSPClient(), { run, next: () => go(index() + 1), prev: () => go(index() - 1), reset }, {
      vim: vimOn(),
      theme: theme(),
    });
    window.addEventListener("beforeunload", () => store.set(codeKey(index()), editor.text));
  });

  createEffect(() => {
    const i = index();
    store.set("lesson", i);
    editor.setText(store.get(codeKey(i), lessons[i].code));
    setOutput([]);
    setErrors("");
    editor.focus();
  });
  createEffect(() => (store.set("vim", vimOn()), editor.setVim(vimOn())));
  createEffect(() => {
    store.set("theme", theme());
    editor.setTheme(theme());
    for (const [k, v] of Object.entries(chromeVars(theme()))) document.documentElement.style.setProperty(k, v);
  });

  return (
    <div class="app">
      <header>
        <span class="brand">Go · Modernized Tour</span>
        <select value={index()} onChange={(e) => go(+e.currentTarget.value)}>
          <For each={lessons}>{(l, i) => <option value={i()}>{`${i() + 1}. ${l.title}`}</option>}</For>
        </select>
        <span class="spacer" />
        <label>
          <input type="checkbox" checked={vimOn()} onChange={(e) => setVimOn(e.currentTarget.checked)} /> Vim
        </label>
        <select value={theme()} onChange={(e) => setTheme(e.currentTarget.value)}>
          <For each={Object.keys(palettes)}>{(name) => <option>{name}</option>}</For>
        </select>
      </header>
      <main>
        <article>
          <h1>{lesson().title}</h1>
          <div innerHTML={lesson().body} />
          <nav>
            <button disabled={index() === 0} onClick={() => go(index() - 1)}>← Prev</button>
            <span>{index() + 1} / {lessons.length}</span>
            <button disabled={index() === lessons.length - 1} onClick={() => go(index() + 1)}>Next →</button>
          </nav>
        </article>
        <section class="work">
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
    </div>
  );
}
