import { messageCatalogs } from "../packages/i18n/scripts/vite";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [messageCatalogs()],
  test: {
    environment: "node",
    include: ["src/**/*.test.ts"],
    pool: "forks",
    // Windows control-server tests spawn powershell.exe to verify real directory and named-pipe ACLs;
    // cold .NET/AMSI startup on CI runners can exceed Vitest's default 5s timeout.
    // oxlint-disable-next-line landmines/no-flake-masking -- the cold powershell.exe start above is real work, not a flake.
    testTimeout: 20_000,
    coverage: {
      enabled: true,
      provider: "v8",
      reporter: ["text", "json-summary"],
      thresholds: { lines: 80, functions: 80, statements: 80, branches: 80 },
    },
  },
});
