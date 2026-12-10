import { createResource, For, Show } from "solid-js";
import { index } from "./content/tour";

// The Tour's license text, loaded with this page only.
const loadLicense = () => import("./content/tour/LICENSE?raw").then((m) => m.default as string);

/** About this site, and the attribution the Tour of Go's BSD license asks for. */
export default function About() {
  const [license] = createResource(loadLicense);
  const src = index.source;
  return (
    <div class="lesson about">
      <h1>About this site</h1>
      <p>
        <b>Go Modernized Tour</b> is an independent project: an interactive Go tutorial with an editor that
        understands Go, running entirely in your browser. It is <b>not</b> the official <i>A Tour of Go</i>, and
        it is not affiliated with or endorsed by Google or the Go project. The official tour is at{" "}
        <a href="https://go.dev/tour/" target="_blank" rel="noopener">go.dev/tour</a>.
      </p>

      <h2>The lessons</h2>
      <p>
        The lesson text, programs and images are converted from{" "}
        <a href="https://go.dev/tour/" target="_blank" rel="noopener"><i>A Tour of Go</i></a>, Copyright The Go
        Authors, used under the BSD 3-Clause license reproduced below. Source:{" "}
        <code>{src.module}</code> at <code>{src.version}</code>, directory <code>{src.dir}</code>.
      </p>
      <p>The conversion keeps the lessons about Go as they are. It changes the following:</p>
      <ul>
        <For each={index.changes}>{(c) => <li>{c}</li>}</For>
        <li>Links to go.dev pages are absolute; links between lessons stay on this site.</li>
        <li>Pages are laid out by this site; programs are shown in this site's editor.</li>
        <li>Programs leave out the <code>//go:build OMIT</code> lines of the Tour's source files, as the official tour does.</li>
      </ul>
      <p>
        Programs run on the <a href="https://go.dev/play/" target="_blank" rel="noopener">Go Playground</a>.
        The exercise checks (the Check button on some exercises) are this site's own code, not part of the
        Tour.
      </p>

      <h2>Other code and data</h2>
      <ul>
        <li>
          Hover and signature documentation is generated from the doc comments of the Go standard library and{" "}
          <code>golang.org/x/tour</code> (BSD 3-Clause, Copyright The Go Authors).
        </li>
        <li>
          The completion fuzzy matcher is copied from gopls (<code>golang.org/x/tools</code>, BSD 3-Clause,
          Copyright The Go Authors).
        </li>
        <li>
          The editor is built on CodeMirror, <code>@replit/codemirror-vim</code> and SolidJS (MIT licenses).
        </li>
      </ul>
      <p class="muted">Go and the Go logo are trademarks of Google LLC.</p>

      <h2>License of <i>A Tour of Go</i></h2>
      <Show when={license()} fallback={<p class="muted">{license.error ? "The license text could not be loaded." : "Loading…"}</p>}>
        <pre class="license">{license()}</pre>
      </Show>
    </div>
  );
}
