// Lessons converted from the Tour of Go (golang.org/x/website, _content/tour;
// BSD-3-Clause, © The Go Authors) by analysis/cmd/gencontent. Everything under
// ./tour and ./code is generated (`make content`); don't edit it by hand.
//
// The index (the lesson tree, ~6 KB) ships with the main bundle; each
// chapter's text and programs are a separate chunk, loaded on first visit.
import type { Chapter, Index } from "./types";
import indexJSON from "./tour/index.json";

export const index = indexJSON as Index;

const loaders = import.meta.glob<Chapter>("./tour/chapters/*.json", { import: "default" });
const cache = new Map<string, Promise<Chapter>>();

export function loadChapter(id: string): Promise<Chapter> {
  let p = cache.get(id);
  if (!p) {
    const load = loaders[`./tour/chapters/${id}.json`];
    if (!load) return Promise.reject(new Error(`no chapter ${id}`));
    p = load();
    p.catch(() => cache.delete(id)); // retry on the next visit
    cache.set(id, p);
  }
  return p;
}

/** A page's place in the tour: chapter id and 1-based page number. */
export interface PageRef {
  chapter: string;
  n: number;
}

/** Every page in reading order. */
export const pages: PageRef[] = index.chapters.flatMap((c) => c.pages.map((_, i) => ({ chapter: c.id, n: i + 1 })));

export function pageIndex(r: PageRef): number {
  return pages.findIndex((p) => p.chapter === r.chapter && p.n === r.n);
}

export function chapterEntry(id: string) {
  return index.chapters.find((c) => c.id === id);
}

export function partOf(chapter: string) {
  return index.parts.find((p) => p.chapters.includes(chapter));
}

export const pageHash = (r: PageRef) => `#/${r.chapter}/${r.n}`;

/** Parses "#/<chapter>/<n>"; undefined if it names no page. */
export function parsePageHash(hash: string): PageRef | undefined {
  const m = /^#\/([a-z]+)\/(\d+)$/.exec(hash);
  if (!m) return;
  const r = { chapter: m[1], n: +m[2] };
  return pageIndex(r) >= 0 ? r : undefined;
}
