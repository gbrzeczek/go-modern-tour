import { LSPPlugin, type LSPClient } from "@codemirror/lsp-client";
import { setDiagnostics, type Action, type Diagnostic } from "@codemirror/lint";
import type { ChangeSpec } from "@codemirror/state";

// Mirrors lsplite's Diagnostic.Data: quick fixes travel with the diagnostic,
// so applying one needs no round trip to the worker.
interface LspPosition { line: number; character: number }
interface LspRange { start: LspPosition; end: LspPosition }
interface LspDiagnostic {
  range: LspRange;
  severity?: number;
  source?: string;
  message: string;
  data?: { fixes?: { title: string; edits: { range: LspRange; newText: string }[] }[] };
}

const severities = ["error", "error", "warning", "info", "hint"] as const;

/**
 * Replacement for @codemirror/lsp-client's publishDiagnostics handler that
 * also turns the server's quick fixes into lint actions (shown as buttons in
 * the diagnostic tooltip and the lint panel). Install as a client-level
 * notification handler, which takes precedence over the extension's.
 */
export function publishDiagnostics(
  client: LSPClient,
  params: { uri: string; version?: number; diagnostics: LspDiagnostic[] },
): boolean {
  const file = client.workspace.getFile(params.uri);
  if (!file || (params.version != null && params.version != file.version)) return false;
  const view = file.getView();
  const plugin = view && LSPPlugin.get(view);
  if (!view || !plugin) return false;

  // Positions refer to the last document the server saw; map them through
  // any edits made since.
  const pos = (p: LspPosition) => plugin.unsyncedChanges.mapPos(plugin.fromPosition(p, plugin.syncedDoc));
  const diagnostics = params.diagnostics.map((item): Diagnostic => {
    const actions: Action[] = (item.data?.fixes ?? []).map((fix) => ({
      name: fix.title,
      apply(view) {
        const changes: ChangeSpec[] = fix.edits.map((e) => ({ from: pos(e.range.start), to: pos(e.range.end), insert: e.newText }));
        view.dispatch({ changes, userEvent: "quickfix" });
      },
    }));
    return {
      from: pos(item.range.start),
      to: pos(item.range.end),
      severity: severities[item.severity ?? 1] ?? "error",
      source: item.source,
      message: item.message,
      actions,
    };
  });
  view.dispatch(setDiagnostics(view.state, diagnostics));
  return true;
}
