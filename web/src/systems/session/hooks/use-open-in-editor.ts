import * as m from "@compozy/i18n/messages/session_actions";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";

import { notifyUser } from "@/lib/user-feedback";
import { filesKeys } from "@/systems/files";
import {
  type CompozyShellBridge,
  desktopShellBridge,
  lastOpenTarget,
  EDITOR_SETTINGS_PATH,
  reportOpenInEditorResult,
  type OpenInEditorResult,
} from "@/systems/os";

import { sessionWorkspacePath } from "../adapters/session-workspace-path";
import { readFilePathResolutionBase, type SessionScope } from "../lib/file-path-resolution-base";
import { resolveFilePath, type FilePathToken } from "@/lib/file-path-links";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

export interface OpenInEditor {
  /** Resolves `token` at click time, asks the desktop shell to open it, and reports failures. */
  open(token: FilePathToken): Promise<void>;
  /** Cmd on macOS, Ctrl elsewhere — the modifier that opens on click. */
  modifier: "meta" | "ctrl";
  /** Windows desktop: drive paths (`C:\x`) name a file and `\` separates segments. */
  windows: boolean;
}

interface EditorHost {
  files: NonNullable<CompozyShellBridge["files"]>;
  /** The desktop runs on Windows: drive paths name a file. */
  windows: boolean;
  queryClient: QueryClient;
  scope: SessionScope;
  locale: Locale;
  openSettings: () => void;
}

async function openPathInEditor(
  token: FilePathToken,
  { files, windows, queryClient, scope, locale, openSettings }: EditorHost
): Promise<void> {
  const { base, roots } = await readFilePathResolutionBase(queryClient, scope);
  const path = resolveFilePath(token, base, { windows });
  if (path === null) {
    notifyUser({
      tone: "error",
      message: m.session_actions_file_not_found_path({ path: token.path }, { locale }),
    });
    return;
  }
  let result: OpenInEditorResult;
  try {
    const params = {
      path,
      ...(token.line !== undefined ? { line: token.line } : {}),
      ...(token.column !== undefined ? { column: token.column } : {}),
      roots,
    };
    result = files.openWith
      ? await files.openWith({ ...params, target: lastOpenTarget() })
      : await files.openInEditor(params);
  } catch {
    result = {
      status: "error",
      code: "editor_failed",
      message: m.session_actions_couldnt_open_the_editor_check_the_editor_command({}, { locale }),
    };
  }
  // The remembered editor went away (US-006.EC-1): re-detect so Open in stops offering it.
  if (result.status === "error" && result.code === "target_unavailable") {
    void queryClient.invalidateQueries({ queryKey: filesKeys.openTargets() });
  }
  reportOpenInEditorResult(result, path, openSettings, locale);
}

/**
 * The desktop-only open action for this session's transcript. `null` on browser and remote
 * clients, on desktop shells without the `files` bridge, and outside a session transcript. Every
 * path link of the transcript reads this value, so its identity must hold between renders.
 */
export function useOpenInEditor(): OpenInEditor | null {
  const locale = useLocale();

  const context = useSessionRuntimeRenderContext();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const bridge = desktopShellBridge();
  const files = bridge?.files;
  if (!files || !context?.sessionId) return null;
  // A user-scope session reports an empty workspace id; its reads live under `@user` (EC-5).
  const scope = {
    sessionId: context.sessionId,
    workspaceId: sessionWorkspacePath(context.workspaceId),
  };
  const windows = bridge.platform === "win32";

  return {
    modifier: bridge.platform === "darwin" ? "meta" : "ctrl",
    windows,
    open: token =>
      openPathInEditor(token, {
        files,
        windows,
        queryClient,
        scope,
        locale,
        openSettings: () => void navigate({ to: EDITOR_SETTINGS_PATH }),
      }),
  };
}
