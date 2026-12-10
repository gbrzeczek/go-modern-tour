// Hover from the keyboard: lsp-client's hoverTooltips() only answers the
// mouse, so this asks the server for textDocument/hover at the cursor and
// shows the answer in the same tooltip (same classes, so the same styles).
// Bound to the app's "hover" command (Alt-K by default) and vim's K.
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
      if (!result || view.state.doc !== doc || view.state.selection.main.head !== pos) return;
      const tip: Tooltip = {
        pos: result.range ? plugin.fromPosition(result.range.start, doc) : pos,
        above: true,
        create() {
          const dom = document.createElement("div");
          dom.className = "cm-lsp-hover-tooltip cm-lsp-documentation";
          dom.innerHTML = render(plugin, result.contents);
          return { dom };
        },
      };
      view.dispatch({ effects: setHover.of(tip) });
    })
    .catch((err) => plugin.reportError("Hover failed", err));
  return true;
}
