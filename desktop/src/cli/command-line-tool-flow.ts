import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import type { MessageBoxOptions } from "electron";

import type { CommandLineToolState } from "./command-line-tool";

/** Boundaries of the install flows: the decision, the privileged link, dialogs, and the marker. */
export interface CommandLineToolFlowDeps {
  readonly ensure: () => Promise<CommandLineToolState>;
  readonly linkWithAdministratorPrivileges: (path: string) => Promise<void>;
  readonly showMessageBox: (options: MessageBoxOptions) => Promise<{ response: number }>;
  /** True once the automatic first-run attempt has been recorded. */
  readonly attempted: () => Promise<boolean>;
  readonly recordAttempt: (state: CommandLineToolState) => Promise<void>;
  readonly log: (message: string, fields: Record<string, unknown>) => void;
}

const INSTALL_BUTTON = 0;

function resultDialog(state: CommandLineToolState): MessageBoxOptions {
  switch (state.status) {
    case "linked":
    case "current":
      return {
        type: "info",
        message: m.desktop_dialog_ready({}, { locale: getLocale() }),
        detail: m.desktop_dialog_ready_detail(
          {
            path: state.path,
            detail: m.desktop_dialog_terminal({}, { locale: getLocale() }),
          },
          { locale: getLocale() }
        ),
      };
    case "existing":
      return {
        type: "info",
        message: m.desktop_dialog_existing({}, { locale: getLocale() }),
        detail: m.desktop_dialog_existing_detail({ path: state.path }, { locale: getLocale() }),
      };
    case "conflict":
      return {
        type: "warning",
        message: m.desktop_dialog_conflict({}, { locale: getLocale() }),
        detail: m.desktop_dialog_conflict_detail({ path: state.path }, { locale: getLocale() }),
      };
    case "directory_unavailable":
      return {
        type: "warning",
        message: m.desktop_dialog_directory({}, { locale: getLocale() }),
        detail: m.desktop_dialog_directory_detail({ path: state.path }, { locale: getLocale() }),
      };
    case "install_failed":
      return {
        type: "warning",
        message: m.desktop_dialog_failed({}, { locale: getLocale() }),
        detail: m.desktop_dialog_failed_detail({}, { locale: getLocale() }),
      };
    case "needs_admin":
      return {
        type: "warning",
        message: m.desktop_dialog_failed({}, { locale: getLocale() }),
        detail: m.desktop_dialog_admin_detail({ path: state.path }, { locale: getLocale() }),
      };
    case "path_required":
      return {
        type: "warning",
        message: m.desktop_dialog_path({}, { locale: getLocale() }),
        detail: m.desktop_dialog_path_detail({ path: state.path }, { locale: getLocale() }),
      };
    case "no_runtime":
      return {
        type: "info",
        message: m.desktop_dialog_external({}, { locale: getLocale() }),
        detail: m.desktop_dialog_external_detail({}, { locale: getLocale() }),
      };
  }
}

async function checkCommandLineTool(deps: CommandLineToolFlowDeps): Promise<CommandLineToolState> {
  try {
    return await deps.ensure();
  } catch (error) {
    deps.log("check compozy command", {
      error: error instanceof Error ? error.message : String(error),
    });
    return { status: "install_failed" };
  }
}

/** Runs the administrator prompt for a link the user asked for, then reports the final state. */
async function linkAsAdministrator(
  deps: CommandLineToolFlowDeps,
  path: string
): Promise<CommandLineToolState> {
  try {
    await deps.linkWithAdministratorPrivileges(path);
  } catch (error) {
    deps.log("install compozy command with administrator access", {
      error: error instanceof Error ? error.message : String(error),
    });
  }
  const state = await checkCommandLineTool(deps);
  return state.status === "needs_admin" ? { status: "install_failed" } : state;
}

/** The app-menu action: always explicit, so it may raise the administrator prompt directly. */
export async function installCommandLineTool(deps: CommandLineToolFlowDeps): Promise<void> {
  let state = await checkCommandLineTool(deps);
  if (state.status === "needs_admin") state = await linkAsAdministrator(deps, state.path);
  deps.log("install compozy command", { status: state.status });
  await deps.showMessageBox(resultDialog(state));
}

/**
 * The first-run attempt: links silently when no privilege is needed, and otherwise asks once
 * before the administrator prompt. It runs once per CompozyOS home; the app menu reruns it.
 */
export async function exposeCommandLineToolOnFirstRun(
  deps: CommandLineToolFlowDeps
): Promise<void> {
  if (await deps.attempted()) return;
  const state = await checkCommandLineTool(deps);
  deps.log("expose compozy command on first run", { status: state.status });
  if (state.status === "no_runtime") return;
  await deps.recordAttempt(state);
  if (state.status === "linked" || state.status === "current") return;
  if (state.status !== "needs_admin") {
    await deps.showMessageBox(resultDialog(state));
    return;
  }
  const { response } = await deps.showMessageBox({
    type: "question",
    buttons: [
      m.desktop_dialog_install({}, { locale: getLocale() }),
      m.desktop_dialog_later({}, { locale: getLocale() }),
    ],
    defaultId: INSTALL_BUTTON,
    cancelId: 1,
    message: m.desktop_dialog_question({}, { locale: getLocale() }),
    detail:
      m.desktop_dialog_intro({}, { locale: getLocale() }) +
      m.desktop_dialog_approval({}, { locale: getLocale() }),
  });
  if (response !== INSTALL_BUTTON) return;
  await deps.showMessageBox(resultDialog(await linkAsAdministrator(deps, state.path)));
}
