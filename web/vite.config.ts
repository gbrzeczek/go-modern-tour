import { defineConfig } from "vite";
import solid from "vite-plugin-solid";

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
        rewrite: () => "/compile",
      },
    },
  },
});
