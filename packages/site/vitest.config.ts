import { messageCatalogs } from "../i18n/scripts/vite";
import react from "@vitejs/plugin-react";
import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vitest/config";

const siteRoot = fileURLToPath(new URL(".", import.meta.url));
const sharedExclude = ["**/node_modules/**", "**/out/**", "**/.next/**"];

// `.test.ts` suites that render into jsdom or read browser globals (`document` / `DOMParser`).
// All other `.test.ts` / `.spec.ts` suites run in the lightweight `site-node` project without jsdom.
const siteDomTsTests = [
  "components/site/__tests__/use-url-backed-value.test.ts",
  "lib/__tests__/docs-route-metadata.test.ts",
  "lib/__tests__/public-route-metadata.test.ts",
  "lib/__tests__/sdk-reference.test.ts",
];

export default defineConfig({
  plugins: [messageCatalogs(), react()],
  resolve: {
    dedupe: ["fumadocs-core"],
    alias: {
      "@": fileURLToPath(new URL(".", import.meta.url)),
      "@compozy/ui/utils": fileURLToPath(new URL("../ui/src/lib/utils.ts", import.meta.url)),
      "@compozy/ui/tokens.css": fileURLToPath(new URL("../ui/src/tokens.css", import.meta.url)),
      "@compozy/ui": fileURLToPath(new URL("../ui/src", import.meta.url)),
      "#site/content": fileURLToPath(new URL(".velite/index.js", import.meta.url)),
    },
  },
  test: {
    // Bounded pool: turbo runs workspace test tasks concurrently (L-030).
    pool: "threads",
    maxWorkers: "50%",
    env: {
      COMPOZY_SITE_ROOT: siteRoot,
    },
    globals: true,
    exclude: sharedExclude,
    server: {
      deps: {
        inline: [/fumadocs-core/, /fumadocs-ui/],
      },
    },
    projects: [
      {
        extends: true,
        test: {
          name: "site-node",
          environment: "node",
          include: ["**/*.{test,spec}.ts"],
          exclude: [...sharedExclude, ...siteDomTsTests],
        },
      },
      {
        extends: true,
        test: {
          name: "site",
          environment: "jsdom",
          setupFiles: ["./vitest.setup.tsx"],
          include: ["**/*.{test,spec}.tsx", ...siteDomTsTests],
          exclude: sharedExclude,
        },
      },
    ],
  },
});
