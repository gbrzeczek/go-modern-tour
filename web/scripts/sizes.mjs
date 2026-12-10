// Reports the production bundle's sizes (gzip -9, as docs/PLAN.md measures
// them) and fails if first paint is over its budget. First paint is the
// entry chunk, the chunks it imports statically, and its CSS: everything
// the browser needs before lesson text and the lesson tree can show.
// Run after `vite build` (needs build.manifest).
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";

const BUDGET_FIRST_PAINT = 150_000; // bytes; KB and MB are decimal, as in PLAN.md
const BUDGET_WASM = 2_500_000;

const dist = new URL("../dist/", import.meta.url).pathname;
const manifest = JSON.parse(readFileSync(join(dist, ".vite/manifest.json"), "utf8"));
const gz = (file) => gzipSync(readFileSync(join(dist, file)), { level: 9 }).length;
const kb = (n) => `${(n / 1000).toFixed(1)} KB`;

const entry = Object.keys(manifest).find((k) => manifest[k].isEntry);
const firstPaint = new Set();
const visit = (key) => {
  const c = manifest[key];
  if (firstPaint.has(c.file)) return;
  firstPaint.add(c.file);
  for (const css of c.css ?? []) firstPaint.add(css);
  for (const k of c.imports ?? []) visit(k);
};
visit(entry);

let total = 0;
console.log("First paint (entry + static imports + CSS), gzip -9:");
for (const f of firstPaint) {
  const n = gz(f);
  total += n;
  console.log(`  ${f.padEnd(44)} ${kb(n)}`);
}
console.log(`  ${"total".padEnd(44)} ${kb(total)} (budget ${kb(BUDGET_FIRST_PAINT)})`);

console.log("Lazy JS chunks, gzip -9:");
const assets = readdirSync(join(dist, "assets"));
for (const f of assets.filter((f) => f.endsWith(".js") && !firstPaint.has(`assets/${f}`)).sort()) {
  console.log(`  ${("assets/" + f).padEnd(44)} ${kb(gz(`assets/${f}`))}`);
}
let failed = total > BUDGET_FIRST_PAINT;
for (const f of assets.filter((f) => f.endsWith(".wasm"))) {
  const n = gz(`assets/${f}`);
  console.log(`WASM assets/${f}: ${kb(statSync(join(dist, "assets", f)).size)} raw, ${kb(n)} gzip -9`);
  if (f.startsWith("analysis-") && n > BUDGET_WASM) (console.log(`  over the core WASM budget (${kb(BUDGET_WASM)})`), (failed = true));
}
if (failed) {
  console.error("Size budget exceeded (see docs/PLAN.md, Budgets).");
  process.exit(1);
}
