export interface RunEvent {
  kind: "stdout" | "stderr";
  message: string;
  delay: number; // nanoseconds
}
export interface RunResult {
  errors: string;
  events: RunEvent[];
  status: number; // the program's exit status
}

/**
 * Compile and run on the Go Playground backend (proxied at /api/compile).
 * Extra files go with the program in the playground's txtar format
 * ("-- name.go --" sections after prog.go); exercise checks use this.
 */
export async function runOnPlayground(
  code: string,
  signal?: AbortSignal,
  extra: Record<string, string> = {},
): Promise<RunResult> {
  let body = code;
  for (const [name, src] of Object.entries(extra)) body += `${body.endsWith("\n") ? "" : "\n"}-- ${name} --\n${src}`;
  const res = await fetch("/api/compile", {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ version: "2", body, withVet: "true" }),
    signal,
  });
  if (!res.ok) throw new Error(`playground: HTTP ${res.status}`);
  const j = await res.json();
  return {
    errors: j.Errors ?? "",
    events: (j.Events ?? []).map((e: any) => ({ kind: e.Kind, message: e.Message, delay: e.Delay ?? 0 })),
    status: j.Status ?? 0,
  };
}

/** Output split into text and the images x/tour/pic prints ("IMAGE:<base64 PNG>"). */
export type OutputPart = { kind: "stdout" | "stderr"; text: string } | { kind: "image"; src: string };

export function splitImages(ev: RunEvent): OutputPart[] {
  if (!ev.message.includes("IMAGE:")) return [{ kind: ev.kind, text: ev.message }];
  const out: OutputPart[] = [];
  let text = "";
  for (const line of ev.message.split(/(?<=\n)/)) {
    const m = /^IMAGE:([A-Za-z0-9+/=]+)\n?$/.exec(line);
    if (m) {
      if (text) out.push({ kind: ev.kind, text }), (text = "");
      out.push({ kind: "image", src: `data:image/png;base64,${m[1]}` });
    } else text += line;
  }
  if (text) out.push({ kind: ev.kind, text });
  return out;
}
