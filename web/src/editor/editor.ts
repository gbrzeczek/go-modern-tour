// The code editor. This module and its CodeMirror dependencies are loaded
// lazily (App.tsx imports it dynamically), so lesson text paints without
// them. Within it, two parts load later still, each in its own chunk:
//  - vim (only when enabled; it never waits for the language server),
//  - the language-server client (lsp.ts): completion, hover, diagnostics,
//    formatting, rename, hover from the keyboard. Highlighting works before it arrives.
import { EditorView, keymap, type KeyBinding } from "@codemirror/view";
import { Compartment, EditorState, Prec, type Extension } from "@codemirror/state";
import { basicSetup } from "codemirror";
import { indentWithTab } from "@codemirror/commands";
import { go } from "@codemirror/lang-go";
import { indentUnit } from "@codemirror/language";
import { themeExtension } from "./themes";
import { isLspCommand, type AppCommand, type Keymap, type LspCommand } from "../keys";

/** App commands the editor's keys and vim ex commands call. */
export type EditorCommands = Record<Exclude<AppCommand, LspCommand>, () => void>;
export type LspActions = Record<LspCommand, (view: EditorView) => boolean>;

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
          basicSetup,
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

  private appKeys(keys: Keymap): Extension {
    const bindings: KeyBinding[] = [];
    for (const [cmd, list] of Object.entries(keys) as [AppCommand, string[]][]) {
      const run =
        isLspCommand(cmd)
          ? (view: EditorView) => this.lsp?.[cmd](view) ?? false
          : () => (this.cmds[cmd](), true);
      for (const key of list) bindings.push({ key, run, preventDefault: true });
    }
    return Prec.high(keymap.of(bindings));
  }

  /** Adds the language-server features once their chunk has loaded. */
  attachLSP(ext: Extension, actions: LspActions) {
    this.lsp = actions;
    this.view.dispatch({ effects: this.lspC.reconfigure(ext) });
  }

  get text() {
    return this.view.state.doc.toString();
  }

  setText(text: string) {
    this.view.dispatch({ changes: { from: 0, to: this.view.state.doc.length, insert: text } });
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
  // Vim ex commands mirroring the app shortcuts.
  private defineEx(Vim: VimModule["Vim"]) {
    if (this.exDefined) return;
    this.exDefined = true;
    const c = this.cmds;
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
