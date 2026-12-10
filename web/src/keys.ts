// App commands and their key bindings. The bindings are CodeMirror key names
// ("Mod-Enter", "Alt-ArrowRight", "Shift-Alt-f"); the user can change them in
// the shortcut sheet (`?`), and the changes are kept in localStorage.
// This module is in the main bundle: the app handles the same keys outside
// the editor (from the lesson text), before the editor chunk has loaded.
import { keyName } from "w3c-keyname";

export type AppCommand = "run" | "check" | "format" | "rename" | "hover" | "next" | "prev" | "toc" | "reset" | "help";
/** Commands served by the language-server chunk: editor only, no-ops until it loads. */
export const lspCommands = ["format", "rename", "hover"] as const;
export type LspCommand = (typeof lspCommands)[number];
export const isLspCommand = (c: AppCommand): c is LspCommand => (lspCommands as readonly string[]).includes(c);
export type Keymap = Record<AppCommand, string[]>;

/** `vim` is the vim ex command or normal-mode key, shown on the sheet. */
export const commands: { id: AppCommand; label: string; vim?: string; editorOnly?: boolean }[] = [
  { id: "run", label: "Run the program", vim: ":run" },
  { id: "check", label: "Check the exercise (exercise pages)", vim: ":check" },
  { id: "format", label: "Format (gofmt)", vim: ":format", editorOnly: true },
  { id: "rename", label: "Rename the identifier under the cursor", editorOnly: true },
  { id: "hover", label: "Show documentation for the identifier under the cursor", vim: "K", editorOnly: true },
  { id: "next", label: "Next page", vim: ":next" },
  { id: "prev", label: "Previous page", vim: ":prev" },
  { id: "toc", label: "Lesson list", vim: ":toc" },
  { id: "reset", label: "Reset the page's program", vim: ":reset" },
  { id: "help", label: "Keyboard shortcuts (this sheet)", vim: ":keys" },
];

export const defaultKeys: Keymap = {
  run: ["Mod-Enter"],
  check: ["Mod-Shift-Enter"],
  format: ["Shift-Alt-f"],
  rename: ["F2"],
  hover: ["Alt-k"],
  next: ["Alt-ArrowRight"],
  prev: ["Alt-ArrowLeft"],
  toc: [],
  reset: [],
  help: [],
};

/** Fixed keys, listed on the sheet but not configurable. */
export const fixedKeys: [string, string][] = [
  ["?", "Keyboard shortcuts (outside the editor)"],
  ["Escape", "Close the lesson list or this sheet"],
  ["Ctrl-Space", "Complete"],
  ["Mod-Shift-Space", "Signature help"],
  ["Mod-/", "Toggle comment"],
  ["Mod-f", "Search in the editor"],
  ["Tab / Shift-Tab", "Indent / dedent (Escape, then Tab, moves focus out)"],
];

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);

const STORE = "keys";

export function loadKeys(): Keymap {
  let saved: Partial<Keymap> = {};
  try {
    saved = JSON.parse(localStorage.getItem(STORE) ?? "{}");
  } catch {
    /* defaults */
  }
  const keys = { ...defaultKeys };
  for (const c of commands) if (Array.isArray(saved[c.id])) keys[c.id] = saved[c.id]!.filter((k) => typeof k === "string");
  return keys;
}

/** Saves only what differs from the defaults, so new defaults reach users. */
export function saveKeys(keys: Keymap) {
  const diff: Partial<Keymap> = {};
  for (const c of commands) if (keys[c.id].join() !== defaultKeys[c.id].join()) diff[c.id] = keys[c.id];
  try {
    if (Object.keys(diff).length) localStorage.setItem(STORE, JSON.stringify(diff));
    else localStorage.removeItem(STORE);
  } catch {
    /* not kept */
  }
}

/**
 * A binding in canonical form, as CodeMirror normalizes it: modifiers in the
 * order Alt, Ctrl, Meta, Shift, "Mod" resolved for this platform, and Shift
 * dropped for single printable characters ("?" not "Shift-?").
 */
export function normalize(binding: string): string {
  const parts = binding.split(/-(?!$)/);
  let name = parts.pop()!;
  if (name === "Space") name = " ";
  let alt = false, ctrl = false, meta = false, shift = false;
  for (const m of parts) {
    if (/^(a|alt)$/i.test(m)) alt = true;
    else if (/^(c|ctrl|control)$/i.test(m)) ctrl = true;
    else if (/^(m|meta|cmd)$/i.test(m)) meta = true;
    else if (/^s(hift)?$/i.test(m)) shift = true;
    else if (/^mod$/i.test(m)) isMac ? (meta = true) : (ctrl = true);
  }
  if (name.length === 1 && name !== " ") {
    if (shift && name.toLowerCase() === name.toUpperCase()) shift = false; // "?" not "Shift-?"
    else if (shift) name = name.toLowerCase();
  }
  return (alt ? "Alt-" : "") + (ctrl ? "Ctrl-" : "") + (meta ? "Meta-" : "") + (shift ? "Shift-" : "") + (name === " " ? "Space" : name);
}

/** The canonical binding of a key press, or "" for a lone modifier. */
export function eventKey(e: KeyboardEvent): string {
  const name = keyName(e);
  if (["Shift", "Control", "Alt", "Meta", "CapsLock", "Dead", "Unidentified"].includes(name)) return "";
  const shiftChar = name.length === 1 && name !== " " && name.toLowerCase() === name.toUpperCase();
  return normalize(
    (e.altKey ? "Alt-" : "") + (e.ctrlKey ? "Ctrl-" : "") + (e.metaKey ? "Meta-" : "") + (e.shiftKey && !shiftChar ? "Shift-" : "") + name,
  );
}

/** Bindings usable inside the editor: with Ctrl, Alt or Meta, or a function key. */
export const editorSafe = (binding: string) => /(^|-)(Alt|Ctrl|Meta)-/.test(binding) || /(^|-)F\d{1,2}$/.test(binding);

const symbols: Record<string, string> = { ArrowRight: "→", ArrowLeft: "←", ArrowUp: "↑", ArrowDown: "↓", Enter: "Enter", " ": "Space" };

/** How a binding is shown: "Ctrl-Enter" or "⌘↩" style for the platform. */
export function display(binding: string): string {
  const parts = normalize(binding).split(/-(?!$)/);
  const name = parts.pop()!;
  const key = symbols[name] ?? (name.length === 1 ? name.toUpperCase() : name);
  const mods = parts.map((m) => (isMac ? { Alt: "⌥", Ctrl: "⌃", Meta: "⌘", Shift: "⇧" }[m] : m));
  return isMac ? mods.join("") + key : [...mods, key].join("-");
}

/** The command bound to a key press, if any. */
export function commandFor(keys: Keymap, e: KeyboardEvent): AppCommand | undefined {
  const k = eventKey(e);
  if (!k) return;
  for (const c of commands) if (keys[c.id].some((b) => normalize(b) === k)) return c.id;
}
