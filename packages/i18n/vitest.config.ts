import { defineConfig } from "vitest/config";

import { messageCatalogs } from "./scripts/vite";

export default defineConfig({
  plugins: [messageCatalogs()],
  test: {
    name: "i18n",
    maxWorkers: 2,
    include: ["src/**/*.test.{ts,tsx}", "scripts/**/*.test.ts"],
  },
});
