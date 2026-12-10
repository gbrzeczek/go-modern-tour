// The keyboard shortcut sheet (`?`, `:keys`): lists every shortcut and lets
// the user change the app commands' bindings (kept by keys.ts).
import { createSignal, For, onCleanup, onMount, Show } from "solid-js";
import { commands, defaultKeys, display, editorSafe, eventKey, fixedKeys, normalize, type AppCommand, type Keymap } from "./keys";

export default function Shortcuts(props: { keys: Keymap; onChange: (k: Keymap) => void; onClose: () => void }) {
  const [recording, setRecording] = createSignal<AppCommand>();
  const [message, setMessage] = createSignal("");
  let panel!: HTMLDivElement;

  const add = (cmd: AppCommand, binding: string) => {
    const keys = { ...props.keys };
    const owner = commands.find((c) => c.id !== cmd && keys[c.id].some((b) => normalize(b) === binding));
    if (owner) keys[owner.id] = keys[owner.id].filter((b) => normalize(b) !== binding);
    if (!keys[cmd].some((b) => normalize(b) === binding)) keys[cmd] = [...keys[cmd], binding];
    props.onChange(keys);
    setMessage(owner ? `${display(binding)} moved from “${owner.label}”.` : "");
  };
  const remove = (cmd: AppCommand, binding: string) => props.onChange({ ...props.keys, [cmd]: props.keys[cmd].filter((b) => b !== binding) });

  // While recording, the next key press (with its modifiers) is the binding.
  const onKey = (e: KeyboardEvent) => {
    const cmd = recording();
    if (!cmd) {
      if (e.key === "Escape") (e.preventDefault(), e.stopPropagation(), props.onClose());
      return;
    }
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape") return (setRecording(undefined), setMessage(""));
    const binding = eventKey(e);
    if (!binding) return; // a lone modifier: wait for the key
    if (!editorSafe(binding)) {
      setMessage(`${display(binding)} would get in the way of typing: use Ctrl, Alt or ${navigator.platform.startsWith("Mac") ? "⌘" : "Meta"}, or a function key.`);
      return;
    }
    setRecording(undefined);
    add(cmd, binding);
  };
  onMount(() => {
    window.addEventListener("keydown", onKey, true);
    panel.focus();
  });
  onCleanup(() => window.removeEventListener("keydown", onKey, true));

  const isDefault = () => commands.every((c) => props.keys[c.id].join() === defaultKeys[c.id].join());

  return (
    <div class="modal-backdrop" onClick={(e) => e.target === e.currentTarget && props.onClose()}>
      <div class="modal shortcuts" role="dialog" aria-modal="true" aria-labelledby="shortcuts-title" tabIndex={-1} ref={panel}>
        <div class="modal-head">
          <h2 id="shortcuts-title">Keyboard shortcuts</h2>
          <button onClick={() => props.onClose()} aria-label="Close">✕</button>
        </div>
        <table>
          <thead>
            <tr>
              <th>Command</th>
              <th>Keys</th>
              <th>Vim</th>
            </tr>
          </thead>
          <tbody>
            <For each={commands}>
              {(c) => (
                <tr>
                  <td>
                    {c.label}
                    <Show when={c.editorOnly}>
                      <small class="muted"> (editor)</small>
                    </Show>
                  </td>
                  <td>
                    <div class="bindings">
                      <For each={props.keys[c.id]}>
                        {(b) => (
                          <span class="binding">
                            <kbd>{display(b)}</kbd>
                            <button class="unbind" aria-label={`Remove ${display(b)} from ${c.label}`} onClick={() => remove(c.id, b)}>
                              ×
                            </button>
                          </span>
                        )}
                      </For>
                      <button
                        class="bind"
                        classList={{ recording: recording() === c.id }}
                        onClick={() => (setRecording(recording() === c.id ? undefined : c.id), setMessage(""))}
                      >
                        {recording() === c.id ? "Press keys… (Esc cancels)" : "+ Add"}
                      </button>
                    </div>
                  </td>
                  <td>
                    <Show when={c.vim}>
                      <code>{c.vim}</code>
                    </Show>
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
        <p class="message" aria-live="polite">{message()}</p>
        <div class="modal-actions">
          <button disabled={isDefault()} onClick={() => (props.onChange(structuredClone(defaultKeys)), setMessage("Defaults restored."))}>
            Restore defaults
          </button>
        </div>
        <h3>Always</h3>
        <table>
          <tbody>
            <For each={fixedKeys}>
              {([k, what]) => (
                <tr>
                  <td>{what}</td>
                  <td>
                    <kbd>{k.includes("-") && k.length > 1 && !k.includes(" ") ? display(k) : k}</kbd>
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
        <p class="muted">
          With Vim on, the editor uses Vim's own keys too (<code>:s</code>, registers, macros, visual block…); the ex commands above
          work in its command line.
        </p>
      </div>
    </div>
  );
}
