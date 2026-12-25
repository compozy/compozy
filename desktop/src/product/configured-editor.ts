import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";

import {
  EditorTemplateError,
  fallbackEditorArgv,
  isWindowsBatchExecutable,
  parseEditorCommand,
} from "./editor-command";
import { failure, OpenFailure } from "./file-open-errors";
import { lookPath, type CommandRunner } from "./login-shell-path";
import type { OpenTargetLocator } from "./open-target-locator";

/** Settings fetch bound; the daemon is on loopback, so anything slower is unavailable. */
export const SETTINGS_TIMEOUT_MS = 2_000;
const XDG_MIME_TIMEOUT_MS = 2_000;
const XDG_MIME_MAX_BYTES = 4 * 1024;

type Fetcher = (input: string, init: RequestInit) => Promise<Response>;

export interface ConfiguredEditorDeps {
  platform: NodeJS.Platform;
  env: NodeJS.ProcessEnv;
  /** The product loopback origin the settings are read from, when a runtime is attached. */
  origin: () => string | null;
  fetch: Fetcher;
  run: CommandRunner;
  isExecutable: (path: string) => Promise<boolean>;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** The operator's `desktop.editor_command`, or the per-OS text editor when it is unset. */
export class ConfiguredEditor {
  readonly #deps: ConfiguredEditorDeps;
  readonly #locator: Pick<OpenTargetLocator, "env">;
  /** The last command read from an origin. A failed read of the same origin uses it. */
  #last: { origin: string; command: string } | null = null;

  constructor(deps: ConfiguredEditorDeps, locator: Pick<OpenTargetLocator, "env">) {
    this.#deps = deps;
    this.#locator = locator;
  }

  /**
   * The current command. A daemon that is too busy to answer in time does not take the editor
   * away: the last command read from the same origin stays in use until a read succeeds.
   */
  async command(): Promise<string> {
    const origin = this.#deps.origin();
    if (!origin) throw failure("editor_unavailable");
    try {
      const command = await this.#read(origin);
      this.#last = { origin, command };
      return command;
    } catch (error) {
      if (this.#last?.origin === origin) return this.#last.command;
      throw error;
    }
  }

  /** Reads `config.desktop.editor_command`; an absent `desktop` (older daemon) means unset. */
  async #read(origin: string): Promise<string> {
    let body: unknown;
    try {
      const response = await this.#deps.fetch(new URL("/api/settings/general", origin).toString(), {
        method: "GET",
        headers: { accept: "application/json" },
        signal: AbortSignal.timeout(SETTINGS_TIMEOUT_MS),
      });
      if (!response.ok) throw new Error(`settings returned HTTP ${response.status}`);
      body = await response.json();
    } catch {
      throw failure("editor_unavailable");
    }
    if (!isRecord(body) || !isRecord(body.config)) throw failure("editor_unavailable");
    const desktop = body.config.desktop;
    if (desktop === undefined || desktop === null) return "";
    if (!isRecord(desktop)) throw failure("editor_unavailable");
    const command = desktop.editor_command;
    if (command === undefined) return "";
    if (typeof command !== "string") throw failure("editor_unavailable");
    return command;
  }

  /** Resolves the argv template and executable; `{path}` stays a placeholder until launch. */
  async prepare(outcome: {
    fallback: boolean;
  }): Promise<{ template: string[]; env: NodeJS.ProcessEnv; awaitExit: boolean }> {
    const command = await this.command();
    let template: string[];
    let awaitExit = false;
    if (command.trim() === "") {
      outcome.fallback = true;
      template = await this.#fallbackTemplate();
      // gtk-launch reports an unknown or broken desktop entry only through its exit status.
      awaitExit = this.#deps.platform === "linux";
    } else {
      const parsed = parseEditorCommand(command);
      if (parsed instanceof EditorTemplateError) {
        throw failure(
          "editor_invalid",
          m.desktop_dialog_invalid_reason({ reason: parsed.message }, { locale: getLocale() })
        );
      }
      template = parsed;
      if (isWindowsBatchExecutable(this.#deps.platform, template[0] ?? "")) {
        throw new OpenFailure("editor_invalid", m.desktop_dialog_exe({}, { locale: getLocale() }));
      }
    }
    const [executable = "", ...args] = template;
    if (this.#deps.platform === "win32") {
      return { template, env: this.#deps.env, awaitExit };
    }
    const env = await this.#locator.env();
    if (executable.includes("/")) return { template, env, awaitExit };
    // A bare name spawn would search relative PATH entries against main's cwd; only an
    // absolute PATH directory may supply the editor.
    const resolved = await lookPath(executable, env.PATH ?? "", this.#deps.isExecutable);
    if (!resolved) throw failure("editor_failed");
    return { template: [resolved, ...args], env, awaitExit };
  }

  async #fallbackTemplate(): Promise<string[]> {
    let handler: string | null = null;
    if (this.#deps.platform === "linux") {
      try {
        const { PATH = "" } = await this.#locator.env();
        // Like the editor: a relative PATH entry must not supply the program.
        const query = await lookPath("xdg-mime", PATH, this.#deps.isExecutable);
        if (query) {
          const output = await this.#deps.run(query, ["query", "default", "text/plain"], {
            env: this.#deps.env,
            timeoutMs: XDG_MIME_TIMEOUT_MS,
            maxBytes: XDG_MIME_MAX_BYTES,
          });
          handler = output.trim() || null;
        }
      } catch {
        handler = null;
      }
    }
    const template = fallbackEditorArgv(this.#deps.platform, "{path}", {
      linuxTextHandler: handler,
      systemRoot: this.#deps.env.SystemRoot,
    });
    if (!template) throw failure("editor_not_configured");
    return template;
  }
}
