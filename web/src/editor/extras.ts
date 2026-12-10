// Small editor behaviours on top of CodeMirror and vim (part of the editor
// chunk):
//  - hover tooltips opened with the mouse close on Escape and on keyboard
//    cursor movement (the keyboard hover, lsp/hover.ts, does the same),
//  - yanked text flashes briefly,
//  - the active line is highlighted only while nothing is selected.
import {
  EditorView, Decoration, ViewPlugin, hasHoverTooltips, closeHoverTooltips,
  type DecorationSet, type ViewUpdate,
} from "@codemirror/view";
import { EditorState, Prec, StateEffect, StateField, type Extension } from "@codemirror/state";

// ---- Closing tooltips from the keyboard ----

// Hover tooltips (opened with the mouse) close when the cursor moves or the
// text changes; a pointer selection leaves them to their own rules.
const closeHoversOnMove = EditorState.transactionExtender.of((tr) =>
  (tr.selection || tr.docChanged) && !tr.isUserEvent("select.pointer") && hasHoverTooltips(tr.startState)
    ? { effects: closeHoverTooltips }
    : null,
);

// Escape closes mouse hover tooltips. It is not consumed, so vim still sees
// it (leaving insert mode, cancelling a pending command).
const closeOnEscape = Prec.highest(
  EditorView.domEventHandlers({
    keydown(e, view) {
      if (e.key !== "Escape") return false;
      if (hasHoverTooltips(view.state)) view.dispatch({ effects: closeHoverTooltips });
      return false;
    },
  }),
);

// ---- Yank flash ----

const flashYank = StateEffect.define<{ from: number; to: number; lines: boolean }[] | null>();
const yankMark = Decoration.mark({ class: "cm-yanked" });
const yankLine = Decoration.line({ class: "cm-yanked" });

const yankField = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    for (const e of tr.effects) {
      if (!e.is(flashYank)) continue;
      if (!e.value) return Decoration.none;
      const ranges = [];
      for (const r of e.value) {
        if (r.lines) {
          // Linewise: whole lines (a range ending at a line start stops before it).
          const first = tr.state.doc.lineAt(r.from).number;
          let last = tr.state.doc.lineAt(r.to).number;
          if (last > first && tr.state.doc.line(last).from === r.to) last--;
          for (let n = first; n <= last; n++) ranges.push(yankLine.range(tr.state.doc.line(n).from));
        } else if (r.to > r.from) {
          ranges.push(yankMark.range(r.from, r.to));
        }
      }
      return Decoration.set(ranges, true);
    }
    return tr.docChanged ? deco.map(tr.changes) : deco;
  },
  provide: (f) => EditorView.decorations.from(f),
});

let yankTimer: ReturnType<typeof setTimeout> | undefined;
/** Highlights the yanked ranges for a moment. */
export function flashYanked(view: EditorView, ranges: { from: number; to: number }[], lines: boolean) {
  clearTimeout(yankTimer);
  view.dispatch({ effects: flashYank.of(ranges.map((r) => ({ ...r, lines }))) });
  yankTimer = setTimeout(() => view.dispatch({ effects: flashYank.of(null) }), 1000);
}

// ---- Active line ----

// codemirror's highlightActiveLine, except that it highlights nothing while
// text is selected: the line background is painted over the selection
// layer, so a selected line holding a cursor (always the case in vim's
// visual modes, every row in block mode) would hide its selection.
const activeLineDeco = Decoration.line({ class: "cm-activeLine" });

function activeLines(view: EditorView): DecorationSet {
  const { ranges } = view.state.selection;
  if (ranges.some((r) => !r.empty)) return Decoration.none;
  const deco = [];
  let last = -1;
  for (const r of ranges) {
    const line = view.lineBlockAt(r.head);
    if (line.from > last) deco.push(activeLineDeco.range(line.from));
    last = line.from;
  }
  return Decoration.set(deco);
}

export const highlightActiveLine = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = activeLines(view);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.selectionSet || u.viewportChanged) this.decorations = activeLines(u.view);
    }
  },
  { decorations: (v) => v.decorations },
);

export const editorExtras: Extension = [closeHoversOnMove, closeOnEscape, yankField];
