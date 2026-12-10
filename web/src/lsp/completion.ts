import { LSPPlugin, showSignatureHelp } from "@codemirror/lsp-client";
import {
  autocompletion,
  completeFromList,
  ifNotIn,
  snippet,
  type Completion,
  type CompletionContext,
  type CompletionResult,
  type CompletionSource,
} from "@codemirror/autocomplete";
import { localCompletionSource, snippets } from "@codemirror/lang-go";
import type { EditorView } from "@codemirror/view";

// Our completion source, used instead of @codemirror/lsp-client's
// serverCompletionSource and lang-go's sources (see editor.ts):
//
//  - Snippet items can carry additionalTextEdits. lsp-client drops the
//    edits of snippet items, but auto-import needs both: `strings.ToUpper(|)`
//    plus the edit that adds `import "strings"`.
//  - lang-go's names from the syntax tree are offered only while the server
//    has nothing (before the type data arrives). Next to the server's items
//    they show as duplicates without types.
//  - lang-go's snippets (forloop, iferr, ...) stay alongside.

interface LspPosition { line: number; character: number }
interface LspRange { start: LspPosition; end: LspPosition }
interface LspTextEdit { range: LspRange; newText: string }
interface LspCompletionItem {
  label: string;
  kind?: number;
  detail?: string;
  sortText?: string;
  filterText?: string;
  insertText?: string;
  insertTextFormat?: number;
  additionalTextEdits?: LspTextEdit[];
  documentation?: string | { kind: "markdown" | "plaintext"; value: string };
}
interface LspCompletionList { isIncomplete: boolean; items: LspCompletionItem[] }

const kindToType: Record<number, string> = {
  2: "method", 3: "function", 4: "class", 5: "property", 6: "variable", 7: "class", 8: "interface",
  9: "namespace", 10: "property", 12: "constant", 13: "constant", 14: "keyword", 20: "constant",
  21: "constant", 22: "class", 25: "type",
};

// lsp-client's lspToSnippet: CodeMirror has no backslash escapes and wants ${1}.
const toSnippet = (text: string) => text.replace(/\\([$}\\])|\$(\d+)/g, (_m, esc, field) => esc || `\${${field}}`);

function apply(text: string, isSnippet: boolean, edits: LspTextEdit[]) {
  return (view: EditorView, c: Completion, from: number, to: number) => {
    if (edits.length) {
      // The edits (an import) lie before the completed word; apply them
      // first, then insert at the mapped range.
      const doc = view.state.doc;
      const plugin = LSPPlugin.get(view)!;
      const changes = view.state.changes(
        edits.map((e) => ({ from: plugin.fromPosition(e.range.start, doc), to: plugin.fromPosition(e.range.end, doc), insert: e.newText })),
      );
      view.dispatch({ changes, userEvent: "input.complete" });
      from = changes.mapPos(from, 1);
      to = changes.mapPos(to, 1);
    }
    if (isSnippet) {
      snippet(toSnippet(text))(view, c, from, to);
      // A call snippet puts the cursor between the parentheses, but nothing
      // was typed there: ask for the signature as "(" would.
      if (text.endsWith("(${1:})")) showSignatureHelp(view);
    } else view.dispatch({ changes: { from, to, insert: text }, selection: { anchor: from + text.length }, userEvent: "input.complete" });
  };
}

const serverSource: CompletionSource = async (context: CompletionContext): Promise<CompletionResult | null> => {
  const plugin = context.view && LSPPlugin.get(context.view);
  if (!plugin) return null;
  const before = context.state.sliceDoc(context.pos - 1, context.pos);
  const word = context.matchBefore(/\w+$/);
  if (!context.explicit && before != "." && !word) return null;
  plugin.client.sync();
  const result = await plugin.client.request<unknown, LspCompletionList | null>("textDocument/completion", {
    position: plugin.toPosition(context.pos),
    textDocument: { uri: plugin.uri },
    context: before == "." ? { triggerKind: 2, triggerCharacter: "." } : { triggerKind: 1 },
  });
  if (!result || !result.items.length) return null;
  const from = word ? word.from : context.pos;
  return {
    from,
    options: result.items.map((item): Completion => {
      const text = item.insertText || item.label;
      const opt: Completion = {
        label: item.filterText || item.label,
        displayLabel: item.label,
        type: item.kind ? kindToType[item.kind] : undefined,
        detail: item.detail,
        sortText: item.sortText,
      };
      const isSnippet = item.insertTextFormat == 2;
      if (isSnippet || item.additionalTextEdits?.length || text != opt.label) {
        opt.apply = apply(text, isSnippet, item.additionalTextEdits ?? []);
      }
      if (item.documentation) {
        const doc = item.documentation;
        opt.info = () => {
          const el = document.createElement("div");
          el.className = "cm-lsp-documentation cm-lsp-completion-documentation";
          el.innerHTML = plugin.docToHTML(doc);
          return el;
        };
      }
      return opt;
    }),
    validFor: result.isIncomplete ? undefined : /^\w*$/,
  };
};

// lang-go's dontComplete: no snippets in strings, comments or declared names.
const dontComplete = ["String", "LineComment", "BlockComment", "DefName", "LabelName", "FieldName", ".", "?."];
const langGoKeywords = "interface struct chan map package go return break continue goto fallthrough else defer range true false nil"
  .split(" ")
  .map((label) => ({ label, type: "keyword" }));
const snippetSource = ifNotIn(dontComplete, completeFromList(snippets));
const keywordSource = ifNotIn(dontComplete, completeFromList(langGoKeywords));

/** The server's items, or lang-go's syntax-only names when it has none. */
const goSource: CompletionSource = async (context) => {
  let server: CompletionResult | null = null;
  try {
    server = await serverSource(context);
  } catch (e) {
    if (!(e && typeof e == "object" && "code" in e && e.code == -32800)) console.error("completion:", e);
  }
  if (server) return server;
  const local = await localCompletionSource(context);
  const kw = await keywordSource(context);
  if (!local && !kw) return null;
  const from = local?.from ?? kw!.from;
  return { from, options: [...(local?.options ?? []), ...(kw?.options ?? [])], validFor: /^\w*$/ };
};

/** Autocompletion for Go: install after basicSetup (its override wins). */
export function goCompletion() {
  return autocompletion({ override: [goSource, snippetSource] });
}
