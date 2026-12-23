import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import {
  desktopShellBridge,
  lastOpenTarget,
  rememberOpenTarget,
  reportOpenInEditorResult,
  EDITOR_SETTINGS_PATH,
  type OpenTarget,
} from "@/systems/os";

import type { FilesRootRef } from "../adapters/files-api";
import type { OpenIn, OpenInRequest } from "../lib/open-in-targets";
import { filesKeys } from "../lib/query-keys";
import { openTargetsOptions, primaryOpenTarget } from "../lib/query-options";
import { absolutePath } from "../lib/file-path";
import { loadRootPaths } from "../lib/root-path";

/**
 * The desktop Open in targets for one root (US-006). The renderer sends a target id and a
 * path; the shell owns detection, confirmation, and launching.
 */
export function useOpenIn(root: FilesRootRef): OpenIn {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [selected, setSelected] = useState(lastOpenTarget);
  const [busy, setBusy] = useState(false);
  const { data: targets = [], isPending } = useQuery(openTargetsOptions());
  const refresh = () => void queryClient.invalidateQueries({ queryKey: filesKeys.openTargets() });
  const openSettings = () => void navigate({ to: EDITOR_SETTINGS_PATH });

  async function open(target: OpenTarget, request: OpenInRequest) {
    const openWith = desktopShellBridge()?.files?.openWith;
    if (busy || !openWith) return;
    setBusy(true);
    let shown = request.path;
    try {
      const { base, project } = await loadRootPaths(queryClient, root);
      const path = request.external ? request.path : absolutePath(base, request.path);
      shown = path;
      const withLine = !request.directory && target.supportsLine;
      const result = await openWith({
        target: target.id,
        path,
        ...(withLine ? { line: request.line ?? 1, column: 1 } : {}),
        roots: [base, project],
      });
      // Transcript links open with the remembered target too, so only an editor is remembered.
      if (result.status === "opened" && target.kind === "editor") {
        rememberOpenTarget(target.id);
        setSelected(target.id);
      }
      // The editor went away since detection (US-006.EC-1): the list must not offer it again.
      if (result.status === "error" && result.code === "target_unavailable") refresh();
      reportOpenInEditorResult(result, path, openSettings, locale);
    } catch {
      reportOpenInEditorResult(
        {
          status: "error",
          code: "editor_failed",
          message: m.files_couldnt_open_the_file_try_again({}, { locale }),
        },
        shown,
        openSettings,
        locale
      );
    } finally {
      setBusy(false);
    }
  }

  return {
    targets,
    loading: isPending,
    primary: primaryOpenTarget(targets, selected),
    busy,
    open,
    refresh,
    openSettings,
  };
}
