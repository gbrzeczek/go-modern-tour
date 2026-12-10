import { EditorView, keymap } from "@codemirror/view";
import { Compartment, EditorState, Prec } from "@codemirror/state";
import { basicSetup } from "codemirror";
import { indentWithTab } from "@codemirror/commands";
import { go } from "@codemirror/lang-go";
import { indentUnit } from "@codemirror/language";
import { vim, Vim } from "@replit/codemirror-vim";
import { formatDocument, formatKeymap } from "@codemirror/lsp-client";
import type { LSPClient } from "@codemirror/lsp-client";
import { themeExtension } from "./themes";
import { FILE_URI } from "../lsp/client";
import { goCompletion } from "../lsp/completion";

export interface EditorCommands {
  run(): void;
  check(): void;
  next(): void;
  prev(): void;
  reset(): void;
  toc(): void;
}

export class TourEditor {
  readonly view: EditorView;
  private vimC = new Compartment();
  private themeC = new Compartment();

  constructor(parent: HTMLElement, client: LSPClient, cmds: EditorCommands, opts: { vim: boolean; theme: string }) {
    const appKeys = keymap.of([
      { key: "Mod-Enter", run: () => (cmds.run(), true) },
      { key: "Mod-Shift-Enter", run: () => (cmds.check(), true) },
      { key: "Alt-ArrowRight", run: () => (cmds.next(), true) },
      { key: "Alt-ArrowLeft", run: () => (cmds.prev(), true) },
    ]);
    this.view = new EditorView({
      parent,
      state: EditorState.create({
        doc: "",
        extensions: [
          this.vimC.of(opts.vim ? vim() : []), // must precede other keymaps
          Prec.high(appKeys),
          basicSetup,
          keymap.of([indentWithTab, ...formatKeymap]),
          indentUnit.of("\t"),
          EditorState.tabSize.of(4),
          go(),
          goCompletion(), // replaces lsp-client's and lang-go's sources
          client.plugin(FILE_URI, "go"),
          this.themeC.of(themeExtension(opts.theme)),
        ],
      }),
    });

    // Vim ex commands mirroring the app shortcuts.
    Vim.defineEx("run", "ru", () => cmds.run());
    Vim.defineEx("check", "che", () => cmds.check());
    Vim.defineEx("next", "n", () => cmds.next());
    Vim.defineEx("prev", "pr", () => cmds.prev());
    Vim.defineEx("reset", "res", () => cmds.reset());
    Vim.defineEx("toc", "to", () => cmds.toc());
    Vim.defineEx("format", "fo", () => formatDocument(this.view));
  }

  get text() {
    return this.view.state.doc.toString();
  }

  setText(text: string) {
    this.view.dispatch({ changes: { from: 0, to: this.view.state.doc.length, insert: text } });
  }

  setVim(on: boolean) {
    this.view.dispatch({ effects: this.vimC.reconfigure(on ? vim() : []) });
  }

  setTheme(name: string) {
    this.view.dispatch({ effects: this.themeC.reconfigure(themeExtension(name)) });
  }

  focus() {
    this.view.focus();
  }
}
