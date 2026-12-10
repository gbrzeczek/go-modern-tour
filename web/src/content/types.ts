// Shapes of the generated content (analysis/internal/gencontent/convert.go).

export interface Page {
  title: string;
  html: string;
  file?: string; // the program, e.g. "basics/packages.go"
  code?: string;
  check?: { name: string; src: string };
}

export interface Chapter {
  id: string;
  title: string;
  pages: Page[];
}

export interface Part {
  id: string;
  title: string;
  description: string; // HTML
  chapters: string[];
}

export interface ChapterEntry {
  id: string;
  title: string;
  description: string;
  pages: string[]; // titles
}

export interface Index {
  source: { module: string; version: string; dir: string };
  parts: Part[];
  chapters: ChapterEntry[];
  changes: string[];
}
