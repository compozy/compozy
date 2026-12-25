import { execFile, execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

import type { Plugin } from "vite";

const root = fileURLToPath(new URL("../", import.meta.url));
const messages = join(root, "messages");
const registry = join(root, "src", "locale-registry.json");
const generator = join(root, "scripts", "generate.ts");
const execute = promisify(execFile);

// Keep the compiler and its SDK outside the Vite config, dependency scan and client graph.
export function messageCatalogs(): Plugin {
  let initialized = false;
  let stop: (() => void) | undefined;
  return {
    name: "compozy:message-catalogs",
    enforce: "pre",
    config(_config, env) {
      if (initialized) return;
      const developing = env.command === "serve" && env.mode !== "test";
      if (
        developing ||
        !process.env.TURBO_HASH ||
        !existsSync(join(root, "generated", "runtime_language.js"))
      ) {
        execFileSync("bun", [generator], { stdio: "inherit" });
      }
      initialized = true;
    },
    configureServer(server) {
      if (server.config.server.watch === null) return;
      server.watcher.add([messages, registry]);
      let timer: ReturnType<typeof setTimeout> | undefined;
      let pending = Promise.resolve();
      function refresh(path: string) {
        const file = resolve(path);
        if (file !== registry && (!file.startsWith(join(messages, "/")) || !file.endsWith(".json")))
          return;
        clearTimeout(timer);
        timer = setTimeout(() => {
          pending = pending.then(async () => {
            try {
              await execute("bun", [generator]);
            } catch (error) {
              const message = String(error);
              server.config.logger.error(message);
              server.ws.send({ type: "error", err: { message, stack: "" } });
            }
          });
        }, 80);
      }
      server.watcher.on("add", refresh).on("change", refresh).on("unlink", refresh);
      stop = () => {
        clearTimeout(timer);
        server.watcher.off("add", refresh).off("change", refresh).off("unlink", refresh);
      };
    },
    closeBundle() {
      stop?.();
    },
  };
}
