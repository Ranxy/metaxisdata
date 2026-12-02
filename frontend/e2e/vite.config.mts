import vue from "@vitejs/plugin-vue";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const here = dirname(fileURLToPath(import.meta.url));

/**
 * The dev-server config for the report bridge harness, which
 * `scripts/verify-report-bridge.mjs` starts.
 *
 * It is deliberately not the SPA's own config: the harness needs none of the
 * API proxies, and HMR would reload the page under the check whenever an
 * unrelated source file changes, throwing away the selection being verified.
 * The alias and the vue-i18n JIT flag are the two settings the mounted component
 * graph does need.
 */
export default defineConfig({
  root: resolve(here, ".."),
  plugins: [vue()],
  define: {
    __INTLIFY_JIT_COMPILATION__: true,
  },
  resolve: {
    alias: {
      "@": resolve(here, "../src"),
    },
  },
  server: {
    hmr: false,
  },
});
