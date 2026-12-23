import { win32 } from "node:path";

import { lookPath, type CommandRunner } from "./login-shell-path";

const MDFIND_TIMEOUT_MS = 2_000;
const MDFIND_MAX_BYTES = 64 * 1024;
const BUNDLE_ATTRIBUTE = "kMDItemCFBundleIdentifier";

/** What identifies an app on this machine: a CLI name, a macOS bundle identifier, or both. */
export interface LocatableApp {
  id: string;
  binary?: string;
  bundle?: string;
  windowsExe?: string;
  darwinOnly?: boolean;
}

/** Where an app was found: an executable to spawn, or a macOS bundle for `/usr/bin/open`. */
export type AppLocation = { kind: "binary"; path: string } | { kind: "bundle"; path: string };

/** The process boundaries detection touches. */
export interface OpenTargetLocatorDeps {
  platform: NodeJS.Platform;
  env: NodeJS.ProcessEnv;
  run: CommandRunner;
  /** The operator login-shell PATH; called at most once per opener (one per app run). */
  loginShellPath: () => Promise<string | null>;
  isExecutable: (path: string) => Promise<boolean>;
}

/** Finds the installed editors and terminals of the Open in catalogs. */
export class OpenTargetLocator {
  readonly #deps: OpenTargetLocatorDeps;
  #loginPath: Promise<string | null> | null = null;

  constructor(deps: OpenTargetLocatorDeps) {
    this.#deps = deps;
  }

  /** The process environment with the operator's login-shell PATH. */
  async env(): Promise<NodeJS.ProcessEnv> {
    this.#loginPath ??= this.#deps.loginShellPath().catch(() => null);
    return { ...this.#deps.env, PATH: (await this.#loginPath) ?? this.#deps.env.PATH ?? "" };
  }

  /** The installed apps by id. A CLI on PATH wins over the macOS bundle. */
  async locate(
    apps: readonly LocatableApp[],
    env: NodeJS.ProcessEnv
  ): Promise<Map<string, AppLocation>> {
    const found = new Map<string, AppLocation>();
    const binaries = await Promise.all(apps.map(app => this.#binary(app, env.PATH ?? "")));
    const missing: LocatableApp[] = [];
    for (const [index, app] of apps.entries()) {
      const path = binaries[index];
      if (path) found.set(app.id, { kind: "binary", path });
      else missing.push(app);
    }
    if (this.#deps.platform !== "darwin") return found;
    const bundles = await this.#bundles(
      missing.flatMap(app => (app.bundle ? [app.bundle] : [])),
      env
    );
    for (const app of missing) {
      const path = app.bundle && bundles.get(app.bundle);
      if (path) found.set(app.id, { kind: "bundle", path });
    }
    return found;
  }

  async #binary(app: LocatableApp, path: string): Promise<string | null> {
    if (!app.binary || (app.darwinOnly && this.#deps.platform !== "darwin")) return null;
    if (this.#deps.platform !== "win32")
      return await lookPath(app.binary, path, this.#deps.isExecutable);
    for (const directory of path.split(";")) {
      if (!win32.isAbsolute(directory)) continue;
      const names = [win32.join(directory, `${app.binary}.exe`)];
      if (app.windowsExe) names.push(win32.join(directory, "..", app.windowsExe));
      for (const executable of names)
        if (await this.#deps.isExecutable(executable)) return executable;
    }
    return null;
  }

  /** One Spotlight query for every identifier; the first path of each identifier wins. */
  async #bundles(ids: readonly string[], env: NodeJS.ProcessEnv): Promise<Map<string, string>> {
    const found = new Map<string, string>();
    if (ids.length === 0) return found;
    let output: string;
    try {
      output = await this.#deps.run(
        "/usr/bin/mdfind",
        [
          "-attr",
          BUNDLE_ATTRIBUTE,
          ids.map(bundle => `${BUNDLE_ATTRIBUTE} == '${bundle}'`).join(" || "),
        ],
        { env, timeoutMs: MDFIND_TIMEOUT_MS, maxBytes: MDFIND_MAX_BYTES }
      );
    } catch {
      return found;
    }
    for (const line of output.split("\n")) {
      const [, path, bundle] = /^(\/.*\.app)\s+kMDItemCFBundleIdentifier = (\S+)$/.exec(line) ?? [];
      if (path && bundle && !found.has(bundle)) found.set(bundle, path);
    }
    return found;
  }
}
