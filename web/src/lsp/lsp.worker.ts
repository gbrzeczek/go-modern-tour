// Web Worker hosting the Go (WASM) language server. Messages are raw
// JSON-RPC strings in both directions.
import "./wasm_exec.js"; // copied from $(go env GOROOT)/lib/wasm by `make wasm`
import wasmURL from "./analysis.wasm?url";
import typeDataURL from "./typedata.bin?url"; // written by `make wasm` (analysis/cmd/gendata)
import importsURL from "./imports.json?url"; // auto-import index, also from gendata

declare const Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> };
type G = typeof globalThis & {
  lspliteSend?: (msg: string) => string;
  lspliteOnNotify?: (msg: string) => void;
  lspliteSetTypeData?: (data: Uint8Array) => string;
  lspliteSetImportIndex?: (data: Uint8Array) => string;
  lspliteReady?: () => void;
};
const g = globalThis as G;

const pending: string[] = [];
let ready = false;

function handle(msg: string) {
  const reply = g.lspliteSend!(msg);
  if (reply) postMessage(reply);
}

g.lspliteOnNotify = (msg) => postMessage(msg);
// Type data is fetched alongside the WASM but never blocks it: until it
// arrives the server checks syntax only, then re-checks open documents.
const fetchData = (url: string, what: string) =>
  fetch(url).then((r) => {
    if (!r.ok) throw new Error(`${what}: HTTP ${r.status}`);
    return r.arrayBuffer();
  });
const typeData = fetchData(typeDataURL, "type data");

g.lspliteReady = () => {
  ready = true;
  for (const m of pending.splice(0)) handle(m);
  typeData
    .then((buf) => {
      const err = g.lspliteSetTypeData!(new Uint8Array(buf));
      if (err) throw new Error(err);
    })
    .catch((e) => console.error("lsplite: type checking disabled:", e))
    // The auto-import index is only needed once the user types a package
    // that isn't imported: fetch it after the type data.
    .then(() => fetchData(importsURL, "import index"))
    .then((buf) => {
      const err = g.lspliteSetImportIndex!(new Uint8Array(buf));
      if (err) throw new Error(err);
    })
    .catch((e) => console.error("lsplite: auto-import disabled:", e));
};

onmessage = (e: MessageEvent<string>) => (ready ? handle(e.data) : pending.push(e.data));

const go = new Go();
WebAssembly.instantiateStreaming(fetch(wasmURL), go.importObject).then((r) => go.run(r.instance));
