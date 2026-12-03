import { gzipSync } from "node:zlib";
import { defineConfig } from "vite";
import type { Plugin } from "vite";
import react from "@vitejs/plugin-react";
function compressedBundles(): Plugin {
  return {
    name: "viewer-compressed-bundles",
    apply: "build",
    generateBundle: {
      order: "post",
      handler(_options, bundle) {
        for (const [name, output] of Object.entries(bundle)) {
          if (!/^assets\/[^/]+-[A-Za-z0-9_-]{8}\.(?:js|css)$/.test(name)) continue;
          const source = output.type === "chunk" ? output.code : output.source;
          this.emitFile({ type: "asset", fileName: name + ".gz", source: gzipSync(source, { level: 9 }) });
        }
      },
    },
  };
}

export default defineConfig({
  plugins: [react(), compressedBundles()],
  server: {
    proxy: {
      "/api/v1": { target: "http://127.0.0.1:8080", changeOrigin: false },
      "/1": { target: "http://127.0.0.1:8080", changeOrigin: false },
    },
  },
});
