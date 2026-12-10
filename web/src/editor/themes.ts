import { EditorView } from "@codemirror/view";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import { tags as t } from "@lezer/highlight";
import type { Extension } from "@codemirror/state";

import { palettes } from "./palettes";

export function themeExtension(name: string): Extension {
  const p = palettes[name] ?? palettes["Tokyo Night"];
  const view = EditorView.theme(
    {
      "&": { color: p.fg, backgroundColor: p.bg, height: "100%" },
      ".cm-content": { caretColor: p.cursor },
      ".cm-cursor, .cm-dropCursor": { borderLeftColor: p.cursor },
      ".cm-selectionBackground, ::selection": { backgroundColor: p.selection },
      // drawSelection's base theme styles the focused selection with a more
      // specific selector ("&dark", only allowed in base themes): without
      // !important its faint default wins, and vim's visual modes, drawn
      // this way, are barely visible.
      "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground": { backgroundColor: `${p.selection} !important` },
      ".cm-activeLine": { backgroundColor: p.line },
      ".cm-gutters": { backgroundColor: p.bg, color: p.gutter, border: "none" },
      ".cm-activeLineGutter": { backgroundColor: p.line },
      ".cm-tooltip, .cm-panels": { backgroundColor: p.panel, color: p.fg, border: `1px solid ${p.gutter}` },
      ".cm-tooltip-autocomplete > ul > li[aria-selected]": { backgroundColor: p.selection, color: p.fg },
      ".cm-fat-cursor": { background: p.cursor, color: p.bg },
      "&:not(.cm-focused) .cm-fat-cursor": { outline: `1px solid ${p.cursor}`, background: "none" },
      // Vim's command line (":", "/"): inputs don't inherit the text colour.
      ".cm-vim-panel, .cm-vim-panel input": { color: p.fg, caretColor: p.cursor, font: "inherit" },
      ".cm-yanked": { backgroundColor: `${p.func}55` }, // the yank flash (extras.ts)
      // Keyboard hover (lsp/hover.ts): diagnostics above the docs.
      ".cm-keyboard-hover .cm-tooltip-lint": { padding: 0, margin: 0 },
      ".cm-keyboard-hover .cm-tooltip-lint + .cm-lsp-documentation": { borderTop: `1px solid ${p.gutter}` },
    },
    { dark: p.dark },
  );
  const highlight = HighlightStyle.define([
    { tag: t.comment, color: p.comment, fontStyle: "italic" },
    { tag: [t.keyword, t.controlKeyword, t.definitionKeyword, t.moduleKeyword, t.operatorKeyword], color: p.keyword },
    { tag: [t.string, t.special(t.string), t.character], color: p.string },
    { tag: [t.number, t.bool, t.null, t.atom], color: p.number },
    { tag: [t.function(t.variableName), t.function(t.propertyName), t.function(t.definition(t.variableName))], color: p.func },
    { tag: [t.typeName, t.standard(t.typeName)], color: p.type },
    { tag: [t.variableName, t.propertyName], color: p.variable },
    { tag: [t.operator, t.punctuation, t.bracket], color: p.punct },
  ]);
  return [view, syntaxHighlighting(highlight)];
}
