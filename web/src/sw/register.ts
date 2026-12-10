// Registers the service worker (production builds only) and reports when
// the site is ready offline and when a new version is waiting. See sw.ts.

export interface SWEvents {
  /** First install finished: everything is cached. */
  offlineReady(): void;
  /** A new version is installed and waiting; call apply() to switch (reloads). */
  updateReady(apply: () => void): void;
}

export function registerServiceWorker(on: SWEvents) {
  if (!import.meta.env.PROD || !("serviceWorker" in navigator)) return;
  const sw = navigator.serviceWorker;
  // Register after load so the precache doesn't compete with first paint.
  const start = async () => {
    let reg: ServiceWorkerRegistration;
    try {
      reg = await sw.register(`${import.meta.env.BASE_URL}sw.js`);
    } catch (e) {
      return console.warn("service worker:", e);
    }
    const apply = () => {
      let reloaded = false;
      sw.addEventListener("controllerchange", () => {
        if (!reloaded) (reloaded = true), location.reload();
      });
      reg.waiting?.postMessage({ type: "SKIP_WAITING" });
    };
    const watch = (w: ServiceWorker | null) =>
      w?.addEventListener("statechange", () => {
        if (w.state !== "installed") return;
        // With a controller this is an update; without, the first install.
        if (sw.controller) on.updateReady(apply);
        else on.offlineReady();
      });
    if (reg.waiting && sw.controller) on.updateReady(apply);
    watch(reg.installing);
    reg.addEventListener("updatefound", () => watch(reg.installing));
    // Long-lived tabs: look for a new version every hour and when shown again.
    let last = Date.now();
    const check = () => {
      if (Date.now() - last < 5 * 60 * 1000) return;
      last = Date.now();
      reg.update().catch(() => {}); // offline: try again later
    };
    setInterval(check, 60 * 60 * 1000);
    document.addEventListener("visibilitychange", () => document.visibilityState === "visible" && check());
  };
  if (document.readyState === "complete") start();
  else window.addEventListener("load", start, { once: true });
}
