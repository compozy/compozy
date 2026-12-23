import { posix, win32 } from "node:path";

import { lookPath, type CommandRunner } from "./login-shell-path";

const MDFIND_TIMEOUT_MS = 2_000;
const MDFIND_MAX_BYTES = 64 * 1024;
const BUNDLE_ATTRIBUTE = "kMDItemCFBundleIdentifier";
/** Where macOS installs apps for every user, in order of preference; `~/Applications` is last. */
const SYSTEM_APP_FOLDERS = ["/System/Applications", "/Applications"] as const;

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
  homedir: () => string;
  fs: { realpath(path: string): Promise<string> };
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

  /**
   * One Spotlight query for every identifier. Spotlight also indexes projects, and any bundle can
   * claim any identifier, so only a bundle whose real path is below an application folder counts.
   * The folder order and then the path decide between copies of the same app.
   */
  async #bundles(ids: readonly string[], env: NodeJS.ProcessEnv): Promise<Map<string, string>> {
    const found = new Map<string, string>();
    if (ids.length === 0) return found;
    let output: string;
    try {
      output = await this.#deps.run(
        "/usr/bin/mdfind",
        [
          // NUL ends each record: a folder name can hold a newline and imitate another record.
          "-0",
          "-attr",
          BUNDLE_ATTRIBUTE,
          ids.map(bundle => `${BUNDLE_ATTRIBUTE} == '${bundle}'`).join(" || "),
        ],
        { env, timeoutMs: MDFIND_TIMEOUT_MS, maxBytes: MDFIND_MAX_BYTES }
      );
    } catch {
      return found;
    }
    const records = output.split("\0").flatMap(record => {
      const [, path, bundle] =
        /^(\/.*\.app)\s+kMDItemCFBundleIdentifier = (\S+)$/s.exec(record) ?? [];
      return path && bundle ? [{ path, bundle }] : [];
    });
    const folders = await this.#appFolders();
    const installed = await Promise.all(
      records.map(async ({ path, bundle }) => {
        const real = await this.#deps.fs.realpath(path).catch(() => null);
        const rank = real ? folders.findIndex(folder => real.startsWith(`${folder}/`)) : -1;
        return real && rank >= 0 ? { bundle, path: real, rank } : null;
      })
    );
    const ordered = installed
      .filter(app => app !== null)
      .sort((left, right) => left.rank - right.rank || (left.path < right.path ? -1 : 1));
    for (const { bundle, path } of ordered) if (!found.has(bundle)) found.set(bundle, path);
    return found;
  }

  /** The folders themselves are not resolved: an application folder that is a link does not count. */
  async #appFolders(): Promise<string[]> {
    const home = this.#deps.homedir();
    const realHome = await this.#deps.fs.realpath(home).catch(() => home);
    return [...SYSTEM_APP_FOLDERS, posix.join(realHome, "Applications")];
  }
}
