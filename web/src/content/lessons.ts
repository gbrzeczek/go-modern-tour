// Lessons converted from the Tour of Go (golang.org/x/website, _content/tour;
// BSD-3-Clause, © The Go Authors) by analysis/cmd/gencontent. The files under
// ./tour and ./code are generated: run `make content`, don't edit them.
// (Interim: every chapter is bundled; the lesson tree loads them lazily.)
import type { Chapter } from "./types";

export interface Lesson {
  id: string;
  title: string;
  body: string; // HTML
  code: string;
}

const chapters = import.meta.glob<Chapter>("./tour/chapters/*.json", { eager: true, import: "default" });
import index from "./tour/index.json";

export const lessons: Lesson[] = index.chapters.flatMap((c) =>
  chapters[`./tour/chapters/${c.id}.json`].pages.map((p, i) => ({
    id: p.file ?? `${c.id}/${i + 1}`,
    title: p.title,
    body: p.html,
    code: p.code ?? "",
  })),
);
