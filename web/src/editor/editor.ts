// The code editor. This module and its CodeMirror dependencies are loaded
// lazily (App.tsx imports it dynamically), so lesson text paints without
// them. Within it, two parts load later still, each in its own chunk:
//  - vim (only when enabled; it never waits for the language server),
//  - the language-server client (lsp.ts): completion, hover, diagnostics,
//    formatting, rename, hover from the keyboard. Highlighting works before it arrives.
import {
  crosshairCursor, drawSelection, dropCursor, EditorView, highlightActiveLineGutter,
  highlightSpecialChars, keymap, lineNumbers, rectangularSelection,
} from "@codemirror/view";
import { Compartment, EditorState, Prec, type Extension } from "@codemirror/state";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { go } from "@codemirror/lang-go";
import {
  bracketMatching, defaultHighlightStyle, foldGutter, foldKeymap, indentOnInput, indentUnit, syntaxHighlighting,
} from "@codemirror/language";
import { highlightSelectionMatches, searchKeymap } from "@codemirror/search";
import { autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap } from "@codemirror/autocomplete";
import { lintKeymap } from "@codemirror/lint";
import { themeExtension } from "./themes";
import { editorExtras, flashYanked, highlightActiveLine } from "./extras";
import { commandFor, isLspCommand, type AppCommand, type Keymap, type LspCommand } from "../keys";

/** App commands the editor's keys and vim ex commands call. */
export type EditorCommands = Record<Exclude<AppCommand, LspCommand>, () => void>;
export type LspActions = Record<LspCommand, (view: EditorView) => boolean>;

// codemirror's basicSetup, spelled out so the undo history can be replaced
// (see setText): history() sits in its own compartment. highlightActiveLine
// is our own (extras.ts).
const setup = (history: Extension): Extension => [
  lineNumbers(),
  highlightActiveLineGutter(),
  highlightSpecialChars(),
  history,
  foldGutter(),
  drawSelection(),
  dropCursor(),
  EditorState.allowMultipleSelections.of(true),
  indentOnInput(),
  syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
  bracketMatching(),
  closeBrackets(),
  autocompletion(),
  rectangularSelection(),
  crosshairCursor(),
  highlightActiveLine,
  highlightSelectionMatches(),
  keymap.of([
    ...closeBracketsKeymap,
    ...defaultKeymap,
    ...searchKeymap,
    ...historyKeymap,
    ...foldKeymap,
    ...completionKeymap,
    ...lintKeymap,
  ]),
];

type VimModule = typeof import("@replit/codemirror-vim");
let vimModule: Promise<VimModule> | undefined;
/** Loads vim (once). Exported so the app can start the download early. */
export const loadVim = () => (vimModule ??= import("@replit/codemirror-vim"));

export class TourEditor {
  readonly view: EditorView;
  private vimC = new Compartment();
  private themeC = new Compartment();
  private keysC = new Compartment();
  private lspC = new Compartment();
  private historyC = new Compartment();
  private vimWanted = false;
  private lsp: LspActions | undefined;

  constructor(
    parent: HTMLElement,
    private cmds: EditorCommands,
    opts: { vim: boolean; theme: string; keys: Keymap; doc?: string },
  ) {
    this.view = new EditorView({
      parent,
      state: EditorState.create({
        doc: opts.doc ?? "",
        extensions: [
          this.vimC.of([]), // must precede other keymaps
          this.keysC.of(this.appKeys(opts.keys)),
          setup(this.historyC.of(history())),
          editorExtras,
          keymap.of([indentWithTab]),
          indentUnit.of("\t"),
          EditorState.tabSize.of(4),
          go(),
          this.lspC.of([]),
          this.themeC.of(themeExtension(opts.theme)),
        ],
      }),
    });
    this.setVim(opts.vim);
  }

  // The app's keys, ahead of vim: vim would take some of them as its own
  // (on macOS it drops Alt from letters, so Alt-K moved the cursor up as k).
  // A plain keydown handler rather than a keymap: CodeMirror runs all
  // keymaps as one handler, so raising one would put every keymap (Escape
  // closing completion, ...) ahead of vim too.
  private appKeys(keys: Keymap): Extension {
    return Prec.highest(
      EditorView.domEventHandlers({
        keydown: (e, view) => {
          const cmd = commandFor(keys, e);
          if (!cmd) return false;
          const done = isLspCommand(cmd) ? (this.lsp?.[cmd](view) ?? false) : (this.cmds[cmd](), true);
          if (done) e.preventDefault();
          return done;
        },
      }),
    );
  }

  /** Adds the language-server features once their chunk has loaded. */
  attachLSP(ext: Extension, actions: LspActions) {
    this.lsp = actions;
    this.view.dispatch({ effects: this.lspC.reconfigure(ext) });
  }

  get text() {
    return this.view.state.doc.toString();
  }

  /**
   * Replaces the program. Unless keepHistory (Reset: undoable), the undo
   * history starts afresh, so undo never brings back another page's program.
   */
  setText(text: string, keepHistory = false) {
    const changes = { from: 0, to: this.view.state.doc.length, insert: text };
    if (keepHistory) return this.view.dispatch({ changes });
    // Dropping the history extension discards its state; adding it back
    // starts an empty one.
    this.view.dispatch({ changes, effects: this.historyC.reconfigure([]) });
    this.view.dispatch({ effects: this.historyC.reconfigure(history()) });
  }

  setVim(on: boolean) {
    this.vimWanted = on;
    if (!on) return this.view.dispatch({ effects: this.vimC.reconfigure([]) });
    loadVim().then((m) => {
      if (!this.vimWanted) return;
      this.defineEx(m.Vim);
      this.view.dispatch({ effects: this.vimC.reconfigure(m.vim()) });
    });
  }

  private exDefined = false;
  // Vim ex commands mirroring the app shortcuts, and a yank that flashes
  // what it copied.
  private defineEx(Vim: VimModule["Vim"]) {
    if (this.exDefined) return;
    this.exDefined = true;
    const c = this.cmds;
    defineYank(Vim);
    Vim.defineEx("run", "ru", () => c.run());
    Vim.defineEx("check", "che", () => c.check());
    Vim.defineEx("next", "n", () => c.next());
    Vim.defineEx("prev", "pr", () => c.prev());
    Vim.defineEx("reset", "res", () => c.reset());
    Vim.defineEx("toc", "to", () => c.toc());
    Vim.defineEx("keys", "ke", () => c.help());
    Vim.defineEx("format", "fo", () => this.lsp?.format(this.view));
    // K, as in vim (keywordprg) and most vim LSP setups: docs under the cursor.
    Vim.defineAction("lspHover", () => void this.lsp?.hover(this.view));
    Vim.mapCommand("K", "action", "lspHover", {}, { context: "normal" });
  }

  setKeys(keys: Keymap) {
    this.view.dispatch({ effects: this.keysC.reconfigure(this.appKeys(keys)) });
  }

  setTheme(name: string) {
    this.view.dispatch({ effects: this.themeC.reconfigure(themeExtension(name)) });
  }

  focus() {
    this.view.focus();
  }
}

type Pos = { line: number; ch: number };
const before = (a: Pos, b: Pos) => a.line < b.line || (a.line == b.line && a.ch < b.ch);
const minPos = (...ps: Pos[]) => ps.reduce((m, p) => (before(p, m) ? p : m));

/**
 * Replaces vim's yank operator with the same behaviour plus a flash of the
 * yanked text, and its "N lines yanked" message in the normal text colour
 * (vim-core shows every message in red, like an error).
 */
function defineYank(Vim: VimModule["Vim"]) {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  Vim.defineOperator("yank", (cm: any, args, ranges, oldAnchor) => {
    const vim = cm.state.vim;
    const end: Pos = vim.visualMode ? minPos(vim.sel.anchor, vim.sel.head, ranges[0].head, ranges[0].anchor) : oldAnchor;
    Vim.getRegisterController().pushText(args.registerName, "yank", cm.getSelection(), args.linewise, vim.visualBlock);
    const view: EditorView = cm.cm6;
    const sels = (cm.listSelections() as { anchor: Pos; head: Pos }[]).map((r) => {
      const a = cm.indexFromPos(r.anchor), b = cm.indexFromPos(r.head);
      return { from: Math.min(a, b), to: Math.max(a, b) };
    });
    flashYanked(view, sels, !!args.linewise);
    const lines = Math.abs(cm.getCursor("end").line - cm.getCursor("start").line) || 1;
    if (lines > 2) {
      // Like vim's 'report' option: only larger yanks are reported.
      const msg = document.createElement("div");
      msg.className = "cm-vim-info";
      msg.textContent = `${lines} lines yanked${args.registerName ? ` into "${args.registerName}` : ""}`;
      cm.openNotification(msg, { bottom: true, duration: 1500 });
    }
    return end;
  });
}
