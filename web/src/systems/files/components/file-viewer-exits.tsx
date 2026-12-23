import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { Button } from "@compozy/ui";
import { AppWindow, Download, FolderOpen } from "@compozy/ui/icons";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";

import type { FilesRootRef } from "../adapters/files-api";
import { useOpenIn } from "../hooks/use-open-in";
import { rawDownloadUrl } from "../lib/file-preview";
import { canOpenInTargets, openTargetActionLabel } from "../lib/open-in-targets";

interface FileExitActionsProps {
  root: FilesRootRef;
  path: string;
  /** Text-like buttons for a notice row; the full-page states lead with a filled one. */
  quiet?: boolean;
}

/** The desktop shell's own ways out; each shows only when this shell offers its target. */
function DesktopExits({ root, path, quiet = false }: FileExitActionsProps) {
  const locale = useLocale();
  const openIn = useOpenIn(root);
  const defaultApp = openIn.targets.find(target => target.id === "default");
  const reveal = quiet ? undefined : openIn.targets.find(target => target.kind === "reveal");
  return (
    <>
      {defaultApp ? (
        <Button
          type="button"
          variant={quiet ? "quiet" : "default"}
          size={quiet ? "xs" : "sm"}
          disabled={openIn.busy}
          onClick={() => void openIn.open(defaultApp, { path })}
        >
          <AppWindow aria-hidden />
          {m.files_open_in_default_app({}, { locale })}
        </Button>
      ) : null}
      {reveal ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={openIn.busy}
          onClick={() => void openIn.open(reveal, { path })}
        >
          <FolderOpen aria-hidden />
          {openTargetActionLabel(reveal, locale)}
        </Button>
      ) : null}
    </>
  );
}

/**
 * The ways out of a file the viewer cannot show whole: the default app and the file manager on
 * this computer's desktop app, and Download everywhere.
 */
export function FileExitActions({ root, path, quiet = false }: FileExitActionsProps): ReactNode {
  const locale = useLocale();
  const local = !isRemoteComputerId(useCurrentComputerId(root.computerId));
  return (
    <>
      {local && canOpenInTargets() ? <DesktopExits root={root} path={path} quiet={quiet} /> : null}
      <Button
        nativeButton={false}
        variant={quiet ? "quiet" : "outline"}
        size={quiet ? "xs" : "sm"}
        render={
          <a
            aria-label={m.files_download({}, { locale })}
            href={rawDownloadUrl(root, path)}
            download={path.slice(path.lastIndexOf("/") + 1)}
            data-testid="file-viewer-exit-download"
          />
        }
      >
        <Download aria-hidden />
        {m.files_download({}, { locale })}
      </Button>
    </>
  );
}
