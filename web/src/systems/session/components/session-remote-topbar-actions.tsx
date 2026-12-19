import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
} from "@compozy/ui";
import { FolderOpen, SquareTerminal } from "@compozy/ui/icons";

import type { ComputerPayload } from "@/systems/computers";

export interface RemoteSessionHeaderControls {
  computer: ComputerPayload;
  disabled: boolean;
  onOpenTerminal: () => void;
  onOpenFiles: () => void;
}

/**
 * Remote-session Terminal and Files menu items (`_uiux.md` U6, US-011/US-012).
 *
 * Truthfully omitted when this device lacks `terminal:operate` (US-011.EC-1) or
 * `files:read`, and disabled while the remote computer is offline or paused.
 */
export function SessionRemoteTopbarActions({
  remote,
  hasFileRoot,
}: {
  remote: RemoteSessionHeaderControls | null;
  hasFileRoot: boolean;
}) {
  const locale = useLocale();

  if (!remote) return null;
  const hasTerminalScope = remote.computer.scopes.includes("terminal:operate");
  const showRemoteFiles = remote.computer.scopes.includes("files:read") && hasFileRoot;
  if (!hasTerminalScope && !showRemoteFiles) return null;
  return (
    <>
      <DropdownMenuSeparator />
      <DropdownMenuGroup>
        <DropdownMenuLabel className="tracking-normal normal-case">
          {remote.computer.name}
        </DropdownMenuLabel>
        {hasTerminalScope && (
          <DropdownMenuItem
            data-testid="session-remote-terminal-action"
            disabled={remote.disabled}
            onClick={remote.onOpenTerminal}
          >
            <SquareTerminal aria-hidden /> {m.transcript_terminal({}, { locale })}
          </DropdownMenuItem>
        )}
        {showRemoteFiles && (
          <DropdownMenuItem
            data-testid="session-remote-files-action"
            disabled={remote.disabled}
            onClick={remote.onOpenFiles}
          >
            <FolderOpen aria-hidden /> {m.transcript_files({}, { locale })}
          </DropdownMenuItem>
        )}
      </DropdownMenuGroup>
    </>
  );
}
