import { proto } from "@protohq/cli/vite";
import { devtools } from "@tanstack/devtools-vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import { defineConfig, mergeConfig, type Plugin } from "vite";

import { splitShellCatalogs } from "../packages/i18n/scripts/shell-catalogs";
import { localeBundleReport } from "../packages/i18n/scripts/bundle";
import { resolveApiProxyOrigin, resolveApiProxyTarget } from "./src/lib/vite-api-proxy-target.ts";
import presentationConfig from "./vite.presentation.ts";

/**
 * onnxruntime-web names its WebAssembly runtime with `new URL(..., import.meta.url)`, so Vite would
 * emit 27 MB into the embedded bundle. The on-device dictation engine loads that runtime from the
 * daemon, which downloads and verifies it on demand, so the emitted copy is never fetched.
 */
function dropOnnxRuntimeWasm(): Plugin {
  return {
    name: "compozy-drop-onnxruntime-wasm",
    apply: "build",
    generateBundle(_options, bundle) {
      for (const [fileName, output] of Object.entries(bundle)) {
        if (output.type === "asset" && /^assets\/ort-wasm-[^/]+\.wasm$/.test(fileName)) {
          delete bundle[fileName];
        }
      }
    },
  };
}

const apiProxyTarget = resolveApiProxyTarget(process.env);
const apiProxyOrigin = resolveApiProxyOrigin(process.env);

export default defineConfig(({ command, mode }) => ({
  plugins: [
    command === "serve" && devtools(),
    tanstackRouter({
      target: "react",
      autoCodeSplitting: true,
    }),
    ...(presentationConfig.plugins ?? []),
    // Prototypes, drafts, flows and the gallery never reach the SPA bundle. `proto dev` and
    // `proto build` reuse this config for the render origin, where the boundary steps aside.
    proto(),
    dropOnnxRuntimeWasm(),
    splitShellCatalogs(),
    // Also reject mock modules in every emitted app chunk. The gallery uses its own graph.
    localeBundleReport(),
  ],
  resolve:
    command === "build" && mode === "profiling"
      ? mergeConfig(presentationConfig, {
          resolve: { alias: { "react-dom/client": "react-dom/profiling" } },
        }).resolve
      : presentationConfig.resolve,
  worker: presentationConfig.worker,
  build: presentationConfig.build,
  server: {
    host: "127.0.0.1",
    proxy: {
      "/api": {
        target: apiProxyTarget,
        changeOrigin: true,
        // Forward window-manager and document-wide event streams to the daemon.
        ws: true,
        headers: {
          Origin: apiProxyOrigin,
        },
      },
    },
  },
}));
