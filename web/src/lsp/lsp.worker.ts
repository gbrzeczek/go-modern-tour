// Web Worker hosting the Go (WASM) language server. Messages are raw
// JSON-RPC strings in both directions.
import "./wasm_exec.js"; // copied from $(go env GOROOT)/lib/wasm by `make wasm`
import wasmURL from "./analysis.wasm?url";

declare const Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> };
type G = typeof globalThis & {
  lspliteSend?: (msg: string) => string;
  lspliteOnNotify?: (msg: string) => void;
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
g.lspliteReady = () => {
  ready = true;
  for (const m of pending.splice(0)) handle(m);
};

onmessage = (e: MessageEvent<string>) => (ready ? handle(e.data) : pending.push(e.data));

const go = new Go();
WebAssembly.instantiateStreaming(fetch(wasmURL), go.importObject).then((r) => go.run(r.instance));
