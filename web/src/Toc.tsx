import { For } from "solid-js";
import { index, pageHash, type PageRef } from "./content/tour";
import { progress, progressKey } from "./progress";

// Exercise pages are the ones the Tour titles "Exercise: ...".
const isExercise = (title: string) => title.startsWith("Exercise:");

/** The lesson tree: parts (the Tour's modules) → chapters → pages. */
export function Toc(props: { current?: PageRef; onClose: () => void }) {
  let panel!: HTMLElement;
  const chapters = new Map(index.chapters.map((c) => [c.id, c]));
  return (
    <div class="toc-backdrop" onClick={(e) => e.target === e.currentTarget && props.onClose()}>
      <nav
        class="toc"
        aria-label="Lessons"
        ref={(el) => {
          panel = el;
          // Bring the current page into view once rendered.
          queueMicrotask(() => {
            const here = panel.querySelector<HTMLElement>("[aria-current=page]");
            here?.scrollIntoView({ block: "center" });
            (here ?? panel).focus({ preventScroll: true });
          });
        }}
        tabIndex={-1}
      >
        <div class="toc-head">
          <h2>Lessons</h2>
          <button onClick={() => props.onClose()} aria-label="Close the lesson list">✕</button>
        </div>
        <For each={index.parts}>
          {(part) => (
            <section>
              <h3>{part.title}</h3>
              <For each={part.chapters}>
                {(id) => {
                  const c = chapters.get(id)!;
                  const seen = () => c.pages.filter((t) => progress()[progressKey(id, t)]?.visited).length;
                  return (
                    <details open={props.current?.chapter === id}>
                      <summary>
                        {c.title.replace(/\.$/, "")}
                        <small classList={{ complete: seen() === c.pages.length }}>
                          {seen() ? `${seen()} / ${c.pages.length}` : `${c.pages.length} pages`}
                        </small>
                      </summary>
                      <ol>
                        <For each={c.pages}>
                          {(title, i) => {
                            const here = () => props.current?.chapter === id && props.current.n === i() + 1;
                            const p = () => progress()[progressKey(id, title)];
                            const state = () =>
                              p()?.passed ? "passed" : isExercise(title) ? (p()?.visited ? "exercise seen" : "exercise") : p()?.visited ? "seen" : "";
                            return (
                              <li class={state()} title={p()?.passed ? "Check passed" : isExercise(title) ? "Exercise" : undefined}>
                                <a
                                  href={pageHash({ chapter: id, n: i() + 1 })}
                                  aria-current={here() ? "page" : undefined}
                                  onClick={() => props.onClose()}
                                >
                                  {title}
                                </a>
                              </li>
                            );
                          }}
                        </For>
                      </ol>
                    </details>
                  );
                }}
              </For>
            </section>
          )}
        </For>
        <p class="toc-foot">
          <a href="#/about" onClick={() => props.onClose()}>About this site and credits</a>
        </p>
      </nav>
    </div>
  );
}
