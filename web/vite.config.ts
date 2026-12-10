import { defineConfig } from "vite";
import solid from "vite-plugin-solid";
import { HttpsProxyAgent } from "https-proxy-agent";

// Vite's dev proxy ignores HTTPS_PROXY; honour it (needed in sandboxed/cloud dev environments).
const outboundProxy = process.env.HTTPS_PROXY || process.env.https_proxy;

export default defineConfig({
  plugins: [solid()],
  worker: { format: "es" },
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
