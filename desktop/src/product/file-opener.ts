import { getLocale } from "@compozy/i18n";
import { failure, OpenFailure } from "./file-open-errors";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import { posix, win32 } from "node:path";

import type { BrowserWindow, MessageBoxOptions, MessageBoxReturnValue } from "electron";

import {
  defaultAppNameVerdict,
  defaultAppVerdict,
  type DefaultAppHost,
} from "./default-app-policy";
import { ConfiguredEditor, type ConfiguredEditorDeps } from "./configured-editor";
import { expandEditorArgv } from "./editor-command";
import { FileOpenPolicy } from "./file-open-policy";
import { launchProcess, type Spawner } from "./launch-process";
import {
  isNetworkOrDevicePath,
  isWindowsDrivePath,
  type OpenInEditorParams,
  type OpenInEditorResult,
  type OpenTarget,
  type OpenWithParams,
} from "./open-in-editor-contract";
import { OpenTargetLocator, type OpenTargetLocatorDeps } from "./open-target-locator";
import { editorTemplate, OPEN_TARGETS, openTargetEntry, targetSupportsLine } from "./open-targets";
import {
  locatableTerminal,
  OPEN_TERMINALS,
  openTerminalEntry,
  terminalLaunch,
} from "./open-terminals";

/** Target ids that name no catalog entry. */
const BUILT_IN_TARGETS = new Set(["configured", "default", "reveal"]);

export interface FileOpener {
  listOpenTargets(): Promise<OpenTarget[]>;
  openWith(params: OpenWithParams, window: BrowserWindow | null): Promise<OpenInEditorResult>;
  open(params: OpenInEditorParams, window: BrowserWindow | null): Promise<OpenInEditorResult>;
}

/** Every boundary the opener touches, injected so the decision logic is testable. */
export interface FileOpenerDeps
  extends OpenTargetLocatorDeps, ConfiguredEditorDeps, DefaultAppHost {
  showItemInFolder?: (path: string) => void;
  /** Opens a file with its default app; resolves an error message, empty on success. */
  openPath: (path: string) => Promise<string>;
  fs: {
    realpath(path: string): Promise<string>;
    stat(path: string): Promise<{ isFile(): boolean; isDirectory?(): boolean; mode: number }>;
  };
  showMessageBox(
    window: BrowserWindow | null,
    options: MessageBoxOptions
  ): Promise<MessageBoxReturnValue>;
  spawn: Spawner;
  log: (message: string, fields: Record<string, unknown>) => void;
}

type ConfirmReason = "outside" | "sensitive" | "unknown_type";

interface PreparedLaunch {
  executable: string;
  args: string[];
  env: NodeJS.ProcessEnv;
  cwd?: string;
  /** Wait for the launcher's exit status (bounded) instead of returning at `spawn`. */
  awaitExit: boolean;
  failed: () => OpenFailure;
}

/** A checked target: symlinks are resolved, and it is a file or, where allowed, a directory. */
interface RealTarget {
  path: string;
  directory: boolean;
}

/**
 * Opens a transcript-mentioned file in the operator's editor. Owns every security decision:
 * the renderer supplies only the path, an optional position, and the inside roots.
 */
export class ElectronFileOpener implements FileOpener {
  readonly #deps: FileOpenerDeps;
  readonly #policy: FileOpenPolicy;
  readonly #locator: OpenTargetLocator;
  readonly #configured: ConfiguredEditor;

  constructor(deps: FileOpenerDeps) {
    this.#deps = deps;
    this.#locator = new OpenTargetLocator(deps);
    this.#configured = new ConfiguredEditor(deps, this.#locator);
    this.#policy = new FileOpenPolicy(deps.platform);
  }

  /**
   * The configured editor only when `[desktop] editor_command` is set, then every detected
   * catalog editor, the default app, every detected terminal, and the platform file manager.
   */
  async listOpenTargets(): Promise<OpenTarget[]> {
    const targets: OpenTarget[] = [];
    const command = await this.#configured.command().catch(() => "");
    if (command.trim() !== "") {
      targets.push({
        id: "configured",
        label: m.desktop_dialog_configured({}, { locale: getLocale() }),
        kind: "editor",
        supportsLine: command.includes("{line}"),
      });
    }
    const terminals = OPEN_TERMINALS.flatMap(terminal => {
      const app = locatableTerminal(terminal, this.#deps.platform);
      return app ? [app] : [];
    });
    const env = await this.#locator.env();
    const located = await this.#locator.locate([...OPEN_TARGETS, ...terminals], env);
    for (const { id, label } of OPEN_TARGETS) {
      const location = located.get(id);
      if (!location) continue;
      const supportsLine = targetSupportsLine(id, location);
      targets.push({ id, label, kind: "editor", supportsLine });
    }
    targets.push({
      id: "default",
      label: m.desktop_dialog_default_app({}, { locale: getLocale() }),
      kind: "default",
      supportsLine: false,
    });
    for (const { id, label } of OPEN_TERMINALS) {
      if (located.has(id)) targets.push({ id, label, kind: "terminal", supportsLine: false });
    }
    targets.push({ id: "reveal", label: this.#revealLabel(), kind: "reveal", supportsLine: false });
    return targets;
  }

  #revealLabel(): string {
    if (this.#deps.platform === "darwin") return "Finder";
    return this.#deps.platform === "win32"
      ? m.desktop_dialog_explorer({}, { locale: getLocale() })
      : m.desktop_dialog_folder({}, { locale: getLocale() });
  }

  async openWith(
    params: OpenWithParams,
    window: BrowserWindow | null
  ): Promise<OpenInEditorResult> {
    const { target } = params;
    if (!BUILT_IN_TARGETS.has(target) && !openTargetEntry(target) && !openTerminalEntry(target)) {
      return {
        status: "error",
        code: "target_unknown",
        message: m.desktop_dialog_target_unknown({}, { locale: getLocale() }),
      };
    }
    return this.open(params, window);
  }

  async open(
    params: OpenInEditorParams,
    window: BrowserWindow | null
  ): Promise<OpenInEditorResult> {
    const outcome = { inside: false, fallback: false };
    let result: OpenInEditorResult;
    try {
      result = await this.#open(params, window, outcome);
    } catch (error) {
      if (!(error instanceof OpenFailure)) {
        this.#deps.log("file_open", {
          event: "file_open",
          status: "error",
          code: "internal",
          ...outcome,
        });
        throw error;
      }
      result = { status: "error", code: error.code, message: error.message };
    }
    this.#deps.log("file_open", {
      event: "file_open",
      status: result.status,
      code: result.status === "error" ? result.code : "",
      ...outcome,
    });
    return result;
  }

  async #open(
    params: OpenInEditorParams,
    window: BrowserWindow | null,
    outcome: { inside: boolean; fallback: boolean }
  ): Promise<OpenInEditorResult> {
    // A drive path names no file off Windows; resolving it would show a dialog for a path
    // the agent never wrote.
    if (this.#deps.platform !== "win32" && isWindowsDrivePath(params.path)) {
      throw new OpenFailure(
        "not_found",
        m.desktop_dialog_missing({ path: params.path }, { locale: getLocale() })
      );
    }
    const policy = this.#policy;
    const home = policy.normalize(this.#deps.homedir());
    const lexical = policy.expand(params.path, home);
    if (isNetworkOrDevicePath(lexical))
      throw new TypeError(m.desktop_dialog_local({}, { locale: getLocale() }));
    const target = "target" in params ? String(params.target) : "configured";
    // A program is refused by name before any question: no answer would open it.
    if (target === "default" && defaultAppNameVerdict(this.#deps.platform, lexical) === "refuse") {
      throw failure("unsafe_file");
    }
    const roots = params.roots.map(root => policy.normalize(root));
    const keptRoots = roots.filter(root => !policy.discardsRoot(root, [home]));

    // Lexical gate: nothing touches the filesystem until an outside target is confirmed.
    const lexicalInside = keptRoots.some(root => policy.contains(root, lexical));
    const lexicalSensitive = policy.isSensitive(lexical, [home]);
    let confirmed: string | null = null;
    if (!lexicalInside || lexicalSensitive) {
      const reason = lexicalInside ? "sensitive" : "outside";
      if (!(await this.#confirm(window, lexical, reason))) return { status: "cancelled" };
      confirmed = lexical;
    }

    const allowDirectory = "target" in params && target !== "default";
    const checked = await this.#realTarget(lexical, allowDirectory);
    const real = checked.path;
    const realHome = await this.#realpathOrNull(home);
    const homes = realHome && !policy.same(realHome, home) ? [home, realHome] : [home];
    const realRoots = (await Promise.all(keptRoots.map(root => this.#realpathOrNull(root)))).filter(
      (root): root is string =>
        root !== null && !isNetworkOrDevicePath(root) && !policy.discardsRoot(root, homes)
    );
    const inside = realRoots.some(root => policy.contains(root, real));
    const sensitive = policy.isSensitive(real, homes);
    outcome.inside = inside;
    if ((!inside || sensitive) && !(confirmed && policy.same(confirmed, real))) {
      const reason = inside ? "sensitive" : "outside";
      if (!(await this.#confirm(window, real, reason))) return { status: "cancelled" };
    }

    if (target === "default") return await this.#openDefault(window, lexical, real);
    // Everything fallible (settings, xdg-mime, login-shell PATH) runs before the last check,
    // so nothing awaits between re-validating the target and handing it to the app.
    const launch =
      target === "reveal" ? null : await this.#prepareTarget(target, checked, params, outcome);
    await this.#requireUnchanged(lexical, real);
    if (!launch) {
      if (!this.#deps.showItemInFolder) throw failure("target_unavailable");
      this.#deps.showItemInFolder(real);
      return { status: "opened" };
    }
    await launchProcess(this.#deps.spawn, launch);
    return { status: "opened" };
  }

  /**
   * Opens a file with the operating system's default app. The last step before the launch inspects
   * the same path again, because the file can change while a dialog or the path check waits. The
   * system takes a path and not an open file, so a change after that inspection is not seen.
   */
  async #openDefault(
    window: BrowserWindow | null,
    lexical: string,
    real: string
  ): Promise<OpenInEditorResult> {
    const verdict = await defaultAppVerdict(this.#deps, real);
    if (verdict === "refuse") throw failure("unsafe_file");
    if (verdict === "ask" && !(await this.#confirm(window, real, "unknown_type"))) {
      return { status: "cancelled" };
    }
    await this.#requireUnchanged(lexical, real);
    if ((await defaultAppVerdict(this.#deps, real)) === "refuse") throw failure("unsafe_file");
    if ((await this.#deps.openPath(real)) !== "") {
      throw new OpenFailure(
        "target_unavailable",
        m.desktop_dialog_default_app_failed({ path: real }, { locale: getLocale() })
      );
    }
    return { status: "opened" };
  }

  async #requireUnchanged(lexical: string, real: string): Promise<void> {
    if ((await this.#realpathOrNull(lexical)) === real) return;
    throw new OpenFailure(
      "not_found",
      m.desktop_dialog_changed({ path: lexical }, { locale: getLocale() })
    );
  }

  /** Resolves the program and argv of a configured, catalog editor, or terminal target. */
  async #prepareTarget(
    target: string,
    real: RealTarget,
    params: OpenInEditorParams,
    outcome: { fallback: boolean }
  ): Promise<PreparedLaunch> {
    const position = { path: real.path, line: params.line, column: params.column };
    if (target === "configured") {
      const { template, env, awaitExit } = await this.#configured.prepare(outcome);
      const [executable = "", ...args] = template;
      return {
        executable,
        args: expandEditorArgv(args, position),
        env,
        awaitExit,
        failed: () => failure("editor_failed"),
      };
    }
    const { platform } = this.#deps;
    const editor = openTargetEntry(target);
    const terminal = openTerminalEntry(target);
    const app = editor ?? (terminal && locatableTerminal(terminal, platform));
    const unavailable = () =>
      new OpenFailure(
        "target_unavailable",
        m.desktop_dialog_unavailable(
          { app: editor?.label ?? terminal?.label ?? target },
          { locale: getLocale() }
        )
      );
    const env = await this.#locator.env();
    const location = app && (await this.#locator.locate([app], env)).get(app.id);
    if (!location) throw unavailable();
    if (editor) {
      const [executable = "", ...args] = editorTemplate(
        editor.id,
        location,
        params.line !== undefined
      );
      return {
        executable,
        args: expandEditorArgv(args, position),
        env,
        awaitExit: false,
        failed: () => failure("editor_failed"),
      };
    }
    const folder = real.directory
      ? real.path
      : (platform === "win32" ? win32 : posix).dirname(real.path);
    const launch = terminal && terminalLaunch(terminal, platform, location, folder);
    if (!launch) throw unavailable();
    return { ...launch, env, awaitExit: false, failed: unavailable };
  }

  async #confirm(
    window: BrowserWindow | null,
    path: string,
    reason: ConfirmReason
  ): Promise<boolean> {
    const locale = getLocale();
    // A credential file inside the root is not "outside"; it gets its own question.
    const copy = {
      sensitive: {
        message: m.desktop_dialog_sensitive({}, { locale }),
        detail: m.desktop_dialog_sensitive_detail({ path }, { locale }),
      },
      outside: {
        message: m.desktop_dialog_outside({}, { locale }),
        detail: m.desktop_dialog_outside_detail({ path }, { locale }),
      },
      unknown_type: {
        message: m.desktop_dialog_unknown_type({}, { locale }),
        detail: m.desktop_dialog_unknown_type_detail({ path }, { locale }),
      },
    }[reason];
    const { response } = await this.#deps.showMessageBox(window, {
      type: "warning",
      ...copy,
      buttons: [m.desktop_dialog_open({}, { locale }), m.desktop_dialog_cancel({}, { locale })],
      defaultId: 1,
      cancelId: 1,
      noLink: true,
    });
    return response === 0;
  }

  async #realTarget(lexical: string, allowDirectory: boolean): Promise<RealTarget> {
    const locale = getLocale();
    let real: string;
    try {
      real = await this.#deps.fs.realpath(lexical);
    } catch {
      throw new OpenFailure("not_found", m.desktop_dialog_missing({ path: lexical }, { locale }));
    }
    // A local link can resolve to a UNC or device path; never stat or open it.
    if (isNetworkOrDevicePath(real)) {
      throw new OpenFailure(
        "not_a_file",
        m.desktop_dialog_not_local({ path: lexical }, { locale })
      );
    }
    let file = false;
    let directory = false;
    try {
      const entry = await this.#deps.fs.stat(real);
      file = entry.isFile();
      directory = allowDirectory && entry.isDirectory?.() === true;
    } catch {
      throw new OpenFailure("not_found", m.desktop_dialog_missing({ path: lexical }, { locale }));
    }
    if (!file && !directory)
      throw new OpenFailure("not_a_file", m.desktop_dialog_not_file({ path: lexical }, { locale }));
    return { path: real, directory };
  }

  async #realpathOrNull(path: string): Promise<string | null> {
    try {
      return await this.#deps.fs.realpath(path);
    } catch {
      return null;
    }
  }
}
