// Web Worker hosting the Go (WASM) language server. Messages are raw
// JSON-RPC strings in both directions.
import "./wasm_exec.js"; // copied from $(go env GOROOT)/lib/wasm by `make wasm`
import wasmURL from "./analysis.wasm?url";
import typeDataURL from "./typedata.bin?url"; // written by `make wasm` (analysis/cmd/gendata)
import importsURL from "./imports.json?url"; // auto-import index, also from gendata

// One doc file per package (also from gendata), fetched the first time a
// request needs it: see Server.DocsNeeded.
const docURLs = import.meta.glob<string>("./docs/*.json", { query: "?url", import: "default", eager: true });

declare const Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> };
type G = typeof globalThis & {
  lspliteSend?: (msg: string) => string;
  lspliteOnNotify?: (msg: string) => void;
  lspliteSetTypeData?: (data: Uint8Array) => string;
  lspliteSetImportIndex?: (data: Uint8Array) => string;
  lspliteDocsNeeded?: (msg: string) => string;
  lspliteSetDocs?: (data: Uint8Array) => string;
  lspliteDocsPrefetch?: () => string;
  lspliteReady?: () => void;
};
const g = globalThis as G;

const pending: string[] = [];
let ready = false;

function handle(msg: string) {
  const reply = g.lspliteSend!(msg);
  if (reply) postMessage(reply);
}

const docURL = (path: string) => docURLs[`./docs/${path.replaceAll("/", "_")}.json`];
async function loadDocs(path: string) {
  const url = docURL(path);
  if (!url) return;
  try {
    const err = g.lspliteSetDocs!(new Uint8Array(await fetchData(url, "docs")));
    if (err) throw new Error(err);
  } catch (e) {
    console.error(`lsplite: docs for ${path}:`, e);
  }
}

// Doc files of the packages the program imports (and builtin's), loaded in
// the background after an edit, so completion items can carry docs: the
// server only attaches docs it already has. Requests that show docs wait
// for loads in flight (a few KB each, usually from the cache).
let prefetching = Promise.resolve();
function prefetchDocs() {
  const paths = g.lspliteDocsPrefetch!();
  if (paths) prefetching = Promise.all([prefetching, ...paths.split("\n").map(loadDocs)]).then(() => {});
}
const showsDocs = /"method":"textDocument\/(hover|signatureHelp|completion)"/;

// Messages are handled in order; one that needs a package's docs waits for
// its file (a few KB, fetched once) and the messages after it wait too.
let queue = Promise.resolve();
function enqueue(msg: string) {
  queue = queue.then(async () => {
    if (showsDocs.test(msg)) await prefetching;
    const path = g.lspliteDocsNeeded!(msg);
    if (path) await loadDocs(path);
    handle(msg);
    if (/"method":"textDocument\/did(Open|Change)"/.test(msg)) prefetchDocs();
  });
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
  for (const m of pending.splice(0)) enqueue(m);
  typeData
    .then((buf) => {
      const err = g.lspliteSetTypeData!(new Uint8Array(buf));
      if (err) throw new Error(err);
      queue = queue.then(prefetchDocs); // open documents were re-checked: their imports are known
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

onmessage = (e: MessageEvent<string>) => (ready ? enqueue(e.data) : pending.push(e.data));

const go = new Go();
WebAssembly.instantiateStreaming(fetch(wasmURL), go.importObject).then((r) => go.run(r.instance));
