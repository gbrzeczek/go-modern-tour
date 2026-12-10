import { hoverTooltips, LSPClient, serverDiagnostics, signatureHelp, type Transport } from "@codemirror/lsp-client";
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
    // lsp-client's languageServerExtensions minus its completion (ours
    // replaces it, see completion.ts) and its format/rename keys (the app's
    // keymap binds those, so they can be changed).
    extensions: [hoverTooltips(), signatureHelp(), serverDiagnostics()],
    notificationHandlers: { "textDocument/publishDiagnostics": publishDiagnostics },
  }).connect(
    workerTransport(worker),
  );
}
