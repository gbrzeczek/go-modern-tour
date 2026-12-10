// Language-server features for the editor, loaded as their own chunk after
// the editor core (see editor.ts): highlighting and vim never wait for it.
import { formatDocument, renameSymbol } from "@codemirror/lsp-client";
import type { Extension } from "@codemirror/state";
import type { LspActions } from "../editor/editor";
import { createLSPClient, FILE_URI } from "./client";
import { goCompletion } from "./completion";
import { keyboardHover, showHover } from "./hover";

/** Starts the worker and returns the editor extension plus format/rename/hover. */
export function lspExtension(): { extension: Extension; actions: LspActions } {
  const client = createLSPClient();
  return {
    extension: [goCompletion(), client.plugin(FILE_URI, "go"), keyboardHover],
    actions: { format: formatDocument, rename: renameSymbol, hover: showHover },
  };
}
