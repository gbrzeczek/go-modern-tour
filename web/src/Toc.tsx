import { For } from "solid-js";
import { index, pageHash, type PageRef } from "./content/tour";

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
                  return (
                    <details open={props.current?.chapter === id}>
                      <summary>
                        {c.title.replace(/\.$/, "")}
                        <small>{c.pages.length} pages</small>
                      </summary>
                      <ol>
                        <For each={c.pages}>
                          {(title, i) => {
                            const here = () => props.current?.chapter === id && props.current.n === i() + 1;
                            return (
                              <li>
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
