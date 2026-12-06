import { useQuery, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { desktopShellBridge } from "@/systems/os";
import { runtimeIdentityOptions } from "@/systems/status";
import { workspaceDetailOptions } from "@/systems/workspace";

import { readFilePathResolutionBase } from "../lib/file-path-resolution-base";
import type { FilePathToken } from "../lib/file-path-links";
import { openFilePathInViewer } from "../lib/file-path-viewer-route";
import { sessionDetailOptions } from "../lib/query-options";
import { sessionHasFileRoot } from "../lib/session-file-root";
import { requestSessionReviewChanges } from "./use-session-review-panel-state";
import { useOpenInEditor, type OpenInEditor } from "./use-open-in-editor";
import { useOpenInFilesApp } from "./use-open-in-files-app";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

const WINDOWS_DRIVE = /^[A-Za-z]:[\\/]/;

function looksLikeWindowsPath(path: string | undefined): boolean {
  return path !== undefined && WINDOWS_DRIVE.test(path.trim());
}

export interface FilePathLinks {
  /** Windows host: drive paths name a file and `\` separates segments. */
  windows: boolean;
  /**
   * Plain click: opens the file in the project's Files window, as a tab beside the session.
   * `null` without a file root or outside the desktop shell.
   */
  openInViewer: ((token: FilePathToken) => void) | null;
  /** Desktop Cmd/Ctrl-click: the editor open action (#1167). `null` off desktop. */
  editor: OpenInEditor | null;
  /**
   * A turn's changed-file row: opens Changes focused on the file (US-005.AC-6), or the Files
   * window when it lies outside the root. `null` without a file root.
   */
  openChange: ((path: string) => void) | null;
}

/** A changed-file row's path as a link token: tool paths are absolute or session-relative. */
function changedFileToken(path: string, windows: boolean): FilePathToken {
  const isAbsolute =
    path.startsWith("/") || path.startsWith("~/") || (windows && WINDOWS_DRIVE.test(path));
  return { raw: path, path, relative: !isAbsolute };
}

/**
 * The transcript's path affordances for this session (US-005): the Files window on every client
 * with a session root, plus Cmd/Ctrl-click to the editor in the desktop app. `null` when
 * neither applies, so paths render as plain code.
 */
export function useFilePathLinks(): FilePathLinks | null {
  const context = useSessionRuntimeRenderContext();
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId();
  const remote = isRemoteComputerId(computerId);
  const editor = useOpenInEditor();
  const scope = {
    sessionId: context?.sessionId ?? "",
    workspaceId: context?.workspaceId ?? "",
    computerId,
  };
  const openInFilesApp = useOpenInFilesApp(scope);
  const openInFiles = context && sessionHasFileRoot(context.workspaceId) ? openInFilesApp : null;
  // Passively subscribe to cached daemon/workspace/session metadata scoped to the session's
  // computer so local and remote Windows daemons resolve drive paths under the session host's
  // OS rather than the local controller's platform.
  const { data: runtimeIdentity } = useQuery(
    runtimeIdentityOptions(remote && Boolean(context), computerId)
  );
  const { data: workspaceDetail } = useQuery({
    ...workspaceDetailOptions(scope.workspaceId, computerId),
    enabled: false,
  });
  const { data: sessionDetail } = useQuery({
    ...sessionDetailOptions(scope.workspaceId, scope.sessionId, computerId),
    enabled: false,
  });
  const windows =
    (!remote && desktopShellBridge()?.platform === "win32") ||
    runtimeIdentity?.daemon.os === "windows" ||
    looksLikeWindowsPath(runtimeIdentity?.daemon.user_home_dir) ||
    looksLikeWindowsPath(workspaceDetail?.workspace.root_dir) ||
    looksLikeWindowsPath(sessionDetail?.working_dir);
  if (!context || (!openInFiles && !editor)) return null;
  const resolveRoot = async (token: FilePathToken) => {
    const { base } = await readFilePathResolutionBase(queryClient, scope);
    const root = base.worktreePath ?? base.workspaceRoot;
    if (!root) return null;
    // Only a `~/` path needs the session host daemon user's home directory.
    const home = token.path.startsWith("~/")
      ? await queryClient.ensureQueryData(runtimeIdentityOptions(true, computerId)).then(
          identity => identity.daemon.user_home_dir,
          () => undefined
        )
      : undefined;
    return { root, workingDir: base.workingDir, home };
  };
  return {
    windows,
    editor,
    openInViewer: openInFiles
      ? token =>
          void openFilePathInViewer(
            token,
            {
              sessionId: scope.sessionId,
              resolveRoot: () => resolveRoot(token),
              open: openInFiles,
            },
            { windows }
          )
      : null,
    openChange: openInFiles
      ? path => {
          const token = changedFileToken(path, windows);
          void openFilePathInViewer(
            token,
            {
              sessionId: scope.sessionId,
              resolveRoot: () => resolveRoot(token),
              open: target =>
                target.kind === "file"
                  ? requestSessionReviewChanges(scope.sessionId, { path: target.path })
                  : openInFiles(target),
            },
            { windows }
          );
        }
      : null,
  };
}
