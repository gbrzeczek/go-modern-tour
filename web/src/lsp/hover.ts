// Hover from the keyboard: lsp-client's hoverTooltips() only answers the
// mouse, so this asks the server for textDocument/hover at the cursor and
// shows the answer in the same tooltip (same classes, so the same styles).
// Diagnostics under the cursor come first, above the docs: on an error, the
// error is what you want to read. Bound to the app's "hover" command (Alt-K
// by default) and vim's K.
import { forEachDiagnostic, type Diagnostic } from "@codemirror/lint";
import { LSPPlugin } from "@codemirror/lsp-client";
import { Prec, StateEffect, StateField, type Extension } from "@codemirror/state";
import { EditorView, keymap, showTooltip, type Tooltip } from "@codemirror/view";
import type * as lsp from "vscode-languageserver-protocol";

const setHover = StateEffect.define<Tooltip | null>();

const hoverField = StateField.define<Tooltip | null>({
  create: () => null,
  update(tip, tr) {
    for (const e of tr.effects) if (e.is(setHover)) return e.value;
    // Like the mouse tooltip: gone once the text changes or the cursor moves.
    return tr.docChanged || tr.selection ? null : tip;
  },
  provide: (f) => showTooltip.from(f),
});

const close = (view: EditorView) => {
  if (!view.state.field(hoverField, false)) return false;
  view.dispatch({ effects: setHover.of(null) });
  return true;
};

/** The extension the command needs: the field, and Escape to close (ahead
 * of vim, which would take Escape; it passes Escape on when no hover shows). */
export const keyboardHover: Extension = [hoverField, Prec.highest(keymap.of([{ key: "Escape", run: close }]))];

function render(plugin: LSPPlugin, value: lsp.Hover["contents"]): string {
  const code = (c: lsp.MarkedString) =>
    typeof c == "string" ? plugin.docToHTML(c, "markdown") : plugin.docToHTML("```" + c.language + "\n" + c.value + "\n```", "markdown");
  if (Array.isArray(value)) return value.map(code).join("<br>");
  if (typeof value == "string" || "language" in value) return code(value);
  return plugin.docToHTML(value);
}

/** The diagnostics covering pos, most severe first. */
function diagnosticsAt(view: EditorView, pos: number): Diagnostic[] {
  const found: Diagnostic[] = [];
  forEachDiagnostic(view.state, (d, from, to) => {
    if (from <= pos && pos <= to) found.push(d);
  });
  const rank = { error: 0, warning: 1, info: 2, hint: 3 };
  return found.sort((a, b) => rank[a.severity] - rank[b.severity]);
}

/** Diagnostics as the lint tooltip shows them (same classes and styles). */
function renderDiagnostics(view: EditorView, diags: Diagnostic[]): HTMLElement {
  const ul = document.createElement("ul");
  ul.className = "cm-tooltip-lint";
  for (const d of diags) {
    const li = ul.appendChild(document.createElement("li"));
    li.className = `cm-diagnostic cm-diagnostic-${d.severity}`;
    const text = li.appendChild(document.createElement("span"));
    text.className = "cm-diagnosticText";
    if (d.renderMessage) text.appendChild(d.renderMessage(view));
    else text.textContent = d.message;
  }
  return ul;
}

/** Shows the hover for the cursor. Returns false (key not handled) without the server. */
export function showHover(view: EditorView): boolean {
  const plugin = LSPPlugin.get(view);
  if (!plugin) return false;
  const pos = view.state.selection.main.head;
  plugin.client.sync();
  const doc = view.state.doc;
  plugin.client
    .request<lsp.HoverParams, lsp.Hover | null>("textDocument/hover", {
      position: plugin.toPosition(pos),
      textDocument: { uri: plugin.uri },
    })
    .then((result) => {
      // Dropped if the text or the cursor moved while the server answered.
      if (view.state.doc !== doc || view.state.selection.main.head !== pos) return;
      const diags = diagnosticsAt(view, pos);
      if (!result && !diags.length) return;
      const tip: Tooltip = {
        pos: result?.range && !diags.length ? plugin.fromPosition(result.range.start, doc) : pos,
        above: true,
        create() {
          const dom = document.createElement("div");
          dom.className = "cm-keyboard-hover";
          if (diags.length) dom.appendChild(renderDiagnostics(view, diags));
          if (result) {
            const docs = dom.appendChild(document.createElement("div"));
            docs.className = "cm-lsp-hover-tooltip cm-lsp-documentation";
            docs.innerHTML = render(plugin, result.contents);
          }
          return { dom };
        },
      };
      view.dispatch({ effects: setHover.of(tip) });
    })
    .catch((err) => plugin.reportError("Hover failed", err));
  return true;
}
