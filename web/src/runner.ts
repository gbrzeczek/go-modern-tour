export interface RunEvent {
  kind: "stdout" | "stderr";
  message: string;
  delay: number; // nanoseconds
}
export interface RunResult {
  errors: string;
  events: RunEvent[];
}

/** Compile and run on the Go Playground backend (proxied at /api/compile). */
export async function runOnPlayground(code: string, signal?: AbortSignal): Promise<RunResult> {
  const res = await fetch("/api/compile", {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ version: "2", body: code, withVet: "true" }),
    signal,
  });
  if (!res.ok) throw new Error(`playground: HTTP ${res.status}`);
  const j = await res.json();
  return {
    errors: j.Errors ?? "",
    events: (j.Events ?? []).map((e: any) => ({ kind: e.Kind, message: e.Message, delay: e.Delay ?? 0 })),
  };
}
