import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    name: "client-core",
    environment: "node",
    maxWorkers: 2,
    include: ["src/**/*.test.ts"],
  },
});
