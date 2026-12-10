import { defineConfig } from "vite";
import solid from "vite-plugin-solid";
import { HttpsProxyAgent } from "https-proxy-agent";
import { serviceWorker } from "./src/sw/sw-plugin";

// Vite's dev proxy ignores HTTPS_PROXY; honour it (needed in sandboxed/cloud dev environments).
const outboundProxy = process.env.HTTPS_PROXY || process.env.https_proxy;

export default defineConfig({
  plugins: [solid(), serviceWorker()],
  worker: { format: "es" },
  build: {
    manifest: true, // read by scripts/sizes.mjs
    rolldownOptions: {
      output: {
        // Named vendor chunks (all loaded lazily, see App.tsx): the editor
        // core, vim (only when on) and the language-server client.
        // Modules the main bundle imports itself (w3c-keyname, via keys.ts)
        // must stay out of these groups, or the main bundle would import the
        // whole group statically: dependencies are not pulled in.
        codeSplitting: {
          includeDependenciesRecursively: false,
          groups: [
            { name: "vim", priority: 1, test: /node_modules[\\/]@replit[\\/]codemirror-vim/ },
            { name: "lsp-client", priority: 2, test: /node_modules[\\/](@codemirror[\\/]lsp-client|marked)[\\/]/ },
            {
              name: "codemirror",
              priority: 3,
              test: (id: string) =>
                /node_modules[\\/](@codemirror|@lezer|codemirror|style-mod|crelt|@marijn)[\\/]/.test(id) &&
                !/lsp-client/.test(id),
            },
          ],
        },
      },
    },
  },
  server: {
    // Dev-only proxy to the public Go Playground. For production, self-host
    // golang/playground (or a small proxy) behind the same /api/compile path.
    proxy: {
      "/api/compile": {
        target: "https://play.golang.org",
        changeOrigin: true,
        agent: outboundProxy ? new HttpsProxyAgent(outboundProxy) : undefined,
        rewrite: () => "/compile",
      },
    },
  },
});
