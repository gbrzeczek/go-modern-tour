import { LSPClient, languageServerExtensions, type Transport } from "@codemirror/lsp-client";
import { publishDiagnostics } from "./diagnostics";

/** Transport over postMessage to the WASM language server worker. */
function workerTransport(worker: Worker): Transport {
  const handlers = new Set<(v: string) => void>();
  worker.onmessage = (e: MessageEvent<string>) => handlers.forEach((h) => h(e.data));
  return {
    send: (m) => worker.postMessage(m),
    subscribe: (h) => handlers.add(h),
    unsubscribe: (h) => handlers.delete(h),
  };
}

export const FILE_URI = "file:///tour/main.go";

export function createLSPClient(): LSPClient {
  const worker = new Worker(new URL("./lsp.worker.ts", import.meta.url), { type: "module" });
  return new LSPClient({
    rootUri: "file:///tour",
    extensions: languageServerExtensions(),
    notificationHandlers: { "textDocument/publishDiagnostics": publishDiagnostics },
  }).connect(
    workerTransport(worker),
  );
}
