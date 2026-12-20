import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import type { Plugin } from "vite";

const domainPattern = /[/\\]packages[/\\]i18n[/\\]generated[/\\]([a-z0-9_]+)\.js(?:\?|$)/;
const compilerPattern = /[/\\]@inlang[/\\](?:sdk|paraglide-js)[/\\]/;

// Use the application's real production graph. Keep measurements outside the embedded web assets.
export function localeBundleReport(): Plugin {
  let directory: string;
  return {
    name: "compozy:locale-bundle-report",
    apply: "build",
    configResolved(config) {
      directory = join(config.root, ".artifacts");
    },
    writeBundle(_options, bundle) {
      if (this.environment.name !== "client") return;
      const chunks = Object.values(bundle).filter(output => output.type === "chunk");
      const startup = new Set<string>();
      function include(name: string) {
        const chunk = bundle[name];
        if (!chunk || chunk.type !== "chunk" || startup.has(name)) return;
        startup.add(name);
        for (const dependency of chunk.imports) include(dependency);
      }
      for (const chunk of chunks) if (chunk.isEntry) include(chunk.fileName);

      const domains: { name: string; renderedLength: number; startup: boolean }[] = [];
      let startupBytes = 0;
      let startupGzipBytes = 0;
      let scriptBytes = 0;
      for (const chunk of chunks) {
        const initial = startup.has(chunk.fileName);
        const bytes = Buffer.byteLength(chunk.code);
        scriptBytes += bytes;
        if (initial) {
          startupBytes += bytes;
          startupGzipBytes += gzipSync(chunk.code, { level: 1 }).length;
        }
        for (const id of chunk.moduleIds) {
          if (compilerPattern.test(id))
            this.error("Remove the Paraglide compiler from the client.");
          const name = domainPattern.exec(id)?.[1];
          if (name === "daemon_errors" && initial)
            this.error("Load the daemon error catalog only after a failed request.");
          if (name?.startsWith("native_"))
            this.error(`Remove the native catalog ${name} from the client.`);
          if (name)
            domains.push({
              name,
              startup: initial,
              renderedLength: chunk.modules[id]!.renderedLength,
            });
        }
      }
      const transforms = Array.from(this.getModuleIds()).filter(id => domainPattern.test(id));
      const report = {
        scriptBytes,
        startupBytes,
        startupGzipBytes,
        chunks: chunks.length,
        startupChunks: startup.size,
        transforms: transforms.length,
        domains: domains.sort((a, b) => a.name.localeCompare(b.name)),
      };
      mkdirSync(directory, { recursive: true });
      writeFileSync(join(directory, "i18n-bundle.json"), JSON.stringify(report, null, 2));
    },
  };
}
