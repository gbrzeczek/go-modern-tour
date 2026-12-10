// Writes .br (quality 11) and .gz (level 9) next to every compressible file
// in the given directory, for Caddy's `file_server { precompressed br gzip }`.
// Usage: node precompress.mjs web/dist
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";

const compressible = /\.(js|mjs|css|html|wasm|json|bin|svg|txt|map)$/;
let raw = 0, br = 0, gz = 0, n = 0;

function walk(dir) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name);
    if (e.isDirectory()) walk(p);
    else if (compressible.test(e.name)) {
      const data = readFileSync(p);
      const b = brotliCompressSync(data, {
        params: {
          [constants.BROTLI_PARAM_QUALITY]: 11,
          [constants.BROTLI_PARAM_SIZE_HINT]: data.length,
        },
      });
      const g = gzipSync(data, { level: 9 });
      writeFileSync(p + ".br", b);
      writeFileSync(p + ".gz", g);
      raw += data.length; br += b.length; gz += g.length; n++;
    }
  }
}

walk(process.argv[2]);
const kb = (x) => (x / 1024).toFixed(0) + " KB";
console.log(`precompressed ${n} files: ${kb(raw)} raw, ${kb(gz)} gzip, ${kb(br)} brotli`);
