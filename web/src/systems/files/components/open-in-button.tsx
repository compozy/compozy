import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { createElement, type ReactNode } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  SplitButton,
} from "@compozy/ui";
import { ChevronDown } from "@compozy/ui/icons";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { desktopShellBridge } from "@/systems/os";

import type { FilesRootRef } from "../adapters/files-api";
import { useOpenIn } from "../hooks/use-open-in";
import { openTargetIcon } from "../lib/file-menu";
import { copyPathShortcuts } from "../lib/files-shortcuts";
import {
  canOpenInTargets,
  openTargetActionLabel,
  type OpenInRequest,
} from "../lib/open-in-targets";
import { FileMenuItems } from "./open-in-menu-items";

/**
 * The viewer's Open in split button (`_uiux.md` S5): desktop app only, absent elsewhere
 * (US-006.AC-6). The primary half opens with the last-used target.
 */
export function OpenInButton({
  root,
  path,
  line,
  selectedLine,
  computerId,
  children,
}: {
  root?: FilesRootRef;
  path?: string;
  /** Where the editors land. */
  line?: number;
  /** The line selected in the viewer: adds Copy path with line. */
  selectedLine?: number;
  computerId?: ComputerId;
  children?: ReactNode;
}) {
  const effectiveComputerId = useCurrentComputerId(computerId ?? root?.computerId);
  if (isRemoteComputerId(effectiveComputerId)) return null;
  if (!desktopShellBridge()?.files?.listOpenTargets) return null;
  if (!root || !path) return <>{children}</>;
  if (!canOpenInTargets()) return null;
  return <OpenTargetButton root={root} request={{ path, line }} selectedLine={selectedLine} />;
}

function OpenTargetButton({
  root,
  request,
  selectedLine,
}: {
  root: FilesRootRef;
  request: OpenInRequest;
  selectedLine?: number;
}) {
  const locale = useLocale();

  const openIn = useOpenIn(root);
  const primary = openIn.primary;
  const menuLabel = m.files_choose_application({}, { locale });
  const items = (
    <FileMenuItems
      host="dropdown"
      root={root}
      openIn={openIn}
      request={request}
      selectedLine={selectedLine}
      shortcuts={copyPathShortcuts()}
    />
  );
  if (primary) {
    return (
      <SplitButton
        size="sm"
        variant="outline"
        icon={createElement(openTargetIcon(primary), {
          "aria-hidden": "true",
          className: "size-3.5",
        })}
        label={openTargetActionLabel(primary, locale)}
        disabled={openIn.busy}
        menuLabel={menuLabel}
        menuProps={{ className: "w-auto max-w-none" }}
        onAction={() => void openIn.open(primary, request)}
        data-testid="open-in-split-button"
      >
        {items}
      </SplitButton>
    );
  }
  return (
    <div data-testid="open-in-split-button">
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              size="icon-sm"
              variant="outline"
              aria-label={menuLabel}
              disabled={openIn.busy}
            />
          }
        >
          <ChevronDown />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto">
          {items}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
