import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import type { Plugin } from "vite";

const domainPattern = /[/\\]packages[/\\]i18n[/\\]generated[/\\]([a-z0-9_]+)\.js(?:\?|$)/;
const compilerPattern = /[/\\]@inlang[/\\](?:sdk|paraglide-js)[/\\]/;
const shellRoute = /[/\\]web[/\\]src[/\\]routes[/\\]_app\.tsx(?:\?|$)/;
const heavyModule = /[/\\]node_modules[/\\](?:@tiptap|@xterm|prosemirror(?:-[^/\\]+)?|marked)[/\\]/;
/** The drawing of the map. Its skeleton and its notices have no art, so the shell can have them. */
const mapModule =
  /[/\\]web[/\\]src[/\\]systems[/\\]fleet[/\\](?:stage|layout|characters|offices|city|islands)[/\\]/;
/** The drawings of the agent looks. The shell has only their data and a plain head. */
const lookDrawing = /[/\\]packages[/\\]ui[/\\]src[/\\]agent-looks[/\\](?:library|bodies)[/\\]/;
const mapStyle = /[/\\]web[/\\]src[/\\]systems[/\\]fleet[/\\](offices|city|islands)[/\\]/;
const systemBarrel = /[/\\]web[/\\]src[/\\]systems[/\\][^/\\]+[/\\]index\.ts(?:\?|$)/;

interface Chunk {
  fileName: string;
  code: string;
  isEntry: boolean;
  imports: readonly string[];
  moduleIds: readonly string[];
}

export function measureShell(
  chunks: readonly Chunk[],
  importers: (id: string) => readonly string[],
  enforce = true
) {
  const files = new Map(chunks.map(chunk => [chunk.fileName, chunk]));
  const startup = new Set<string>();
  const shell = new Set<string>();
  function include(name: string, result: Set<string>) {
    const chunk = files.get(name);
    if (!chunk || result.has(name)) return;
    result.add(name);
    for (const dependency of chunk.imports) include(dependency, result);
  }
  let routeFound = false;
  for (const chunk of chunks) {
    if (chunk.isEntry) include(chunk.fileName, startup);
    if (chunk.moduleIds.some(id => shellRoute.test(id))) {
      routeFound = true;
      include(chunk.fileName, shell);
    }
  }
  if (!routeFound) throw new Error("Cannot measure the shell without the _app route.");
  for (const name of startup) shell.add(name);
  const metrics = {
    startupBytes: 0,
    startupGzipBytes: 0,
    shellBytes: 0,
    shellGzipBytes: 0,
    shellFiles: shell.size,
    scriptBytes: 0,
  };
  for (const chunk of chunks) {
    const bytes = Buffer.byteLength(chunk.code);
    metrics.scriptBytes += bytes;
    if (shell.has(chunk.fileName)) {
      const gzip = gzipSync(chunk.code, { level: 1 }).length;
      metrics.shellBytes += bytes;
      metrics.shellGzipBytes += gzip;
      if (startup.has(chunk.fileName)) {
        metrics.startupBytes += bytes;
        metrics.startupGzipBytes += gzip;
      }
    }
    if (!enforce) continue;
    const styles = new Set(chunk.moduleIds.flatMap(id => mapStyle.exec(id)?.[1] ?? []));
    if (styles.size > 1) {
      throw new Error(
        `Load each map style on its own. ${chunk.fileName} has ${[...styles].join(" and ")}.`
      );
    }
    for (const id of chunk.moduleIds) {
      if (id.replaceAll("\\", "/").match(/\/web\/src\/(?:.*\/)?mocks\//)) {
        throw new Error(`Remove the mock module ${id} from the production bundle.`);
      }
      if (
        shell.has(chunk.fileName) &&
        (heavyModule.test(id) || mapModule.test(id) || lookDrawing.test(id))
      ) {
        throw new Error(
          `Load ${id} only when a feature needs it. The shell imports ${chunk.fileName}.`
        );
      }
      if (systemBarrel.test(id)) {
        const caller = importers(id)[0];
        if (caller)
          throw new Error(`Import a feature module in ${caller} instead of the full system ${id}.`);
      }
    }
  }
  return { startup, shell, metrics };
}

/** What one change can add to the first load. The two limits apply together. */
const SHELL_GROWTH_BYTES = 40 * 1024;

export function compareShellBudget(base: number, head: number) {
  if (![base, head].every(value => Number.isSafeInteger(value) && value > 0))
    throw new Error("Supply both shell gzip measurements in bytes.");
  if (head > base * 1.03)
    throw new Error(
      `Shell gzip size increased by more than 3%. Base ${base} bytes, head ${head} bytes.`
    );
  if (head - base > SHELL_GROWTH_BYTES)
    throw new Error(
      `Shell gzip size increased by more than 40 KB. Base ${base} bytes, head ${head} bytes.`
    );
}

// Use the application's real production graph. Keep measurements outside the embedded web assets.
export function localeBundleReport(enforce = true): Plugin {
  let directory: string;
  let renderBuild = false;
  return {
    name: "compozy:locale-bundle-report",
    apply: "build",
    configResolved(config) {
      directory = join(config.root, ".artifacts");
      renderBuild = Boolean(config.define?.["import.meta.env.PROTO_RENDER_BUILD"]);
    },
    writeBundle(_options, bundle) {
      if (renderBuild || this.environment.name !== "client") return;
      const chunks = Object.values(bundle).filter(output => output.type === "chunk");
      const { startup, shell, metrics } = measureShell(
        chunks,
        id => this.getModuleInfo(id)?.dynamicImporters ?? [],
        enforce
      );
      const domains: { name: string; renderedLength: number; startup: boolean; shell: boolean }[] =
        [];
      for (const chunk of chunks) {
        const initial = startup.has(chunk.fileName);
        for (const id of chunk.moduleIds) {
          if (compilerPattern.test(id))
            this.error("Remove the Paraglide compiler from the client.");
          const name =
            domainPattern.exec(id)?.[1] ??
            /virtual:compozy-shell-messages\/([a-z0-9_]+)/.exec(id)?.[1];
          if (name === "daemon_errors" && initial)
            this.error("Load the daemon error catalog only after a failed request.");
          if (name?.startsWith("native_"))
            this.error(`Remove the native catalog ${name} from the client.`);
          if (name)
            domains.push({
              name,
              startup: initial,
              shell: shell.has(chunk.fileName),
              renderedLength: chunk.modules[id]!.renderedLength,
            });
        }
      }
      const transforms = Array.from(this.getModuleIds()).filter(id => domainPattern.test(id));
      const report = {
        ...metrics,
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
