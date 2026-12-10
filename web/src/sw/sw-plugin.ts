// Vite plugin that builds the service worker (sw.ts) into dist/sw.js with
// the list of files to precache, after everything else is written.
import { createHash } from "node:crypto";
import { readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { join, relative } from "node:path";
import { transformWithOxc, type Plugin, type ResolvedConfig } from "vite";

/** Files that are not precached but cached on first use (see sw.ts). */
const runtimeOnly = (f: string) => /^assets\/yaegi[-.]/.test(f);
/** Build outputs the app never fetches. */
const skip = (f: string) => f === "sw.js" || f.startsWith(".vite/") || f.endsWith(".map");

function walk(dir: string, root = dir): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    return statSync(p).isDirectory() ? walk(p, root) : [relative(root, p).split("\\").join("/")];
  });
}

export function serviceWorker(): Plugin {
  let config: ResolvedConfig;
  return {
    name: "gmt-service-worker",
    apply: "build",
    configResolved(c) {
      config = c;
    },
    async closeBundle() {
      const out = config.build.outDir;
      const files = walk(out).filter((f) => !skip(f)).sort();
      const precache = files.filter((f) => !runtimeOnly(f));
      const runtime = files.filter(runtimeOnly);
      // The version changes whenever any file or the worker itself does.
      const src = readFileSync(new URL("./sw.ts", import.meta.url), "utf8");
      const h = createHash("sha256").update(src);
      for (const f of files) h.update(f).update(readFileSync(join(out, f)));
      const version = h.digest("hex").slice(0, 12);

      const { code } = await transformWithOxc(src, "sw.ts");
      const js = code
        .replace(/^export \{\};.*$/m, "")
        .replace(/\b__SW_VERSION__\b/, JSON.stringify(version))
        .replace(/\b__SW_PRECACHE__\b/, JSON.stringify(precache))
        .replace(/\b__SW_RUNTIME__\b/, JSON.stringify(runtime));
      if (/__SW_|^export /m.test(js)) throw new Error("sw-plugin: a placeholder was not replaced");
      writeFileSync(join(out, "sw.js"), js);
      config.logger.info(`sw.js: version ${version}, ${precache.length} files precached, ${runtime.length} on first use`);
    },
  };
}
