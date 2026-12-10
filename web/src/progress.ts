// Progress through the lessons, kept in IndexedDB: pages visited and
// exercise checks passed, shown in the lesson tree.
//
// Records are keyed by chapter and page title ("basics/Packages"), not page
// number, so they stay on the right page if upstream renumbers a chapter
// (saved code is keyed by program path for the same reason, App.tsx).
// Saved code stays in localStorage: it is read synchronously when a page
// opens, so the editor never shows the original program first.
//
// The whole store is small (one record per page, about 100) and is read
// into a signal once at startup; writes go to the signal at once and to
// IndexedDB in the background. Without IndexedDB (blocked storage) progress
// lives for the session only.
import { createSignal } from "solid-js";

export interface PageProgress {
  visited?: number; // first visit, ms since epoch
  passed?: number; // first passed check
}

export type ProgressMap = Record<string, PageProgress>;

export const progressKey = (chapter: string, title: string) => `${chapter}/${title}`;

const DB = "go-modern-tour";
const STORE = "progress";

let dbPromise: Promise<IDBDatabase | undefined> | undefined;
function db(): Promise<IDBDatabase | undefined> {
  return (dbPromise ??= new Promise((resolve) => {
    try {
      const req = indexedDB.open(DB, 1);
      req.onupgradeneeded = () => req.result.createObjectStore(STORE);
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => resolve(undefined);
      req.onblocked = () => resolve(undefined);
    } catch {
      resolve(undefined);
    }
  }));
}

function done<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

const [progress, setProgress] = createSignal<ProgressMap>({});
export { progress };

/** Reads the stored progress into the signal (once, at startup). */
export async function loadProgress() {
  const d = await db();
  if (!d) return;
  try {
    const store = d.transaction(STORE).objectStore(STORE);
    const [keys, values] = await Promise.all([done(store.getAllKeys()), done(store.getAll())]);
    const stored: ProgressMap = {};
    keys.forEach((k, i) => (stored[String(k)] = values[i] as PageProgress));
    // Marks made before the read finished win over stored ones.
    setProgress((now) => {
      const merged = { ...stored };
      for (const [k, v] of Object.entries(now)) merged[k] = { ...stored[k], ...v };
      return merged;
    });
  } catch (e) {
    console.warn("progress:", e);
  }
}

// Merges into the stored record (the startup read may not have finished).
async function put(key: string, value: PageProgress) {
  const d = await db();
  if (!d) return;
  try {
    const store = d.transaction(STORE, "readwrite").objectStore(STORE);
    const old = (await done(store.get(key))) as PageProgress | undefined;
    await done(store.put({ ...value, ...old }, key)); // earlier marks win
  } catch (e) {
    console.warn("progress:", e);
  }
}

function mark(key: string, field: keyof PageProgress) {
  const cur = progress()[key];
  if (cur?.[field]) return;
  const next = { ...cur, [field]: Date.now() };
  setProgress((p) => ({ ...p, [key]: next }));
  put(key, next);
}

export const markVisited = (key: string) => mark(key, "visited");
export const markPassed = (key: string) => mark(key, "passed");
