// Service worker: makes the site work offline after a first visit.
//
// Built by sw-plugin.ts (vite.config.ts), which replaces the two
// placeholders below with the build's file list and a version derived from
// it. Everything the app can load is precached on install: the app shell,
// every lazy chunk (editor, vim, LSP client, lesson chapters), the
// language-server WASM and the data next to it (type data, import index,
// per-package docs), images. File names carry content hashes, so cached
// files never go stale; only index.html and sw.js keep their names.
//
// Updates: a new build means a new sw.js. It installs alongside the old
// one and waits, so an open page keeps getting the files of its own
// version (its lazy chunks included). The page shows "Update available";
// reloading through it tells the waiting worker to take over (SKIP_WAITING),
// which deletes the old version's cache.
export {}; // a module for the type checker; sw-plugin.ts strips this line
const sw = self as unknown as ServiceWorkerGlobalScope;

// Replaced by sw-plugin.ts.
declare const __SW_VERSION__: string, __SW_PRECACHE__: string[], __SW_RUNTIME__: string[];
const VERSION = __SW_VERSION__;
const PRECACHE = __SW_PRECACHE__;
// Files cached on first use instead (the Yaegi runner: too large to
// precache for everyone). Kept across versions while a build lists them.
const RUNTIME = __SW_RUNTIME__;

const PREFIX = "gmt-";
const CACHE = `${PREFIX}${VERSION}`;
const RUNTIME_CACHE = `${PREFIX}runtime`;
const scope = new URL(sw.registration.scope);
const abs = (p: string) => new URL(p, scope).href;
const shell = abs("index.html");
const runtimeURLs = new Set(RUNTIME.map(abs));

sw.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(CACHE).then((cache) => cache.addAll(PRECACHE.map(abs))),
  );
});

sw.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      for (const name of await caches.keys()) {
        if (!name.startsWith(PREFIX) || name === CACHE) continue;
        if (name === RUNTIME_CACHE) {
          // Drop runtime files this version no longer lists.
          const c = await caches.open(name);
          for (const req of await c.keys()) if (!runtimeURLs.has(req.url)) await c.delete(req);
        } else await caches.delete(name);
      }
      await sw.clients.claim();
    })(),
  );
});

sw.addEventListener("message", (event) => {
  if (event.data?.type === "SKIP_WAITING") sw.skipWaiting();
  else if (event.data?.type === "VERSION") event.ports[0]?.postMessage(VERSION);
});

sw.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return; // /api/compile is a POST: always the network
  const url = new URL(req.url);
  if (url.origin !== scope.origin || !url.pathname.startsWith(scope.pathname)) return;

  // Pages are the app shell (routes live in the hash).
  if (req.mode === "navigate") {
    event.respondWith(
      caches
        .open(CACHE)
        .then((c) => c.match(shell))
        .then((hit) => hit ?? fetch(req)),
    );
    return;
  }
  event.respondWith(
    (async () => {
      // ignoreVary: servers may send "Vary: Origin", and module scripts carry an
      // Origin header that the precache requests did not.
      const hit = await caches.match(req, { ignoreSearch: true, ignoreVary: true, cacheName: CACHE });
      if (hit) return hit;
      const key = url.origin + url.pathname;
      if (!runtimeURLs.has(key)) return fetch(req);
      const runtime = await caches.open(RUNTIME_CACHE);
      const kept = await runtime.match(key, { ignoreVary: true });
      if (kept) return kept;
      const res = await fetch(req);
      if (res.ok) await runtime.put(key, res.clone());
      return res;
    })(),
  );
});
