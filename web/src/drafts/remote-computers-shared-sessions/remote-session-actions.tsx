import { FileDiff, FolderOpen, SquareTerminal } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { ComputerFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SessionPrimaryAction } from "@/systems/session/components/session-primary-action";

function RemoteSessionToolButton({
  label,
  disabled,
  children,
}: {
  label: string;
  disabled: boolean;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            disabled={disabled}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

/** The window head's controls: terminal, files, review, stop and the panel toggles. */
export function RemoteSessionActions({
  computer,
  canOperateTerminal,
  disabled,
  isRunning,
  compact,
  railOpen,
  onToggleRail,
  terminalControl,
}: {
  computer: ComputerFixture | null;
  canOperateTerminal?: boolean;
  disabled: boolean;
  isRunning: boolean;
  compact: boolean;
  railOpen: boolean;
  onToggleRail: () => void;
  terminalControl?: ReactNode;
}) {
  const suffix = computer ? ` on ${computer.name}` : "";
  const hasTerminalScope =
    canOperateTerminal ?? (!computer || computer.scopes.includes("terminal:operate"));
  const hasFilesScope = !computer || computer.scopes.includes("files:read");
  return (
    <>
      {terminalControl}
      {!compact && hasTerminalScope && !terminalControl && (
        <RemoteSessionToolButton disabled={disabled} label={`Terminal${suffix}`}>
          <SquareTerminal aria-hidden="true" className="size-4" />
        </RemoteSessionToolButton>
      )}
      {!compact && hasFilesScope && (
        <>
          <RemoteSessionToolButton disabled={disabled} label={`Files${suffix}`}>
            <FolderOpen aria-hidden="true" className="size-4" />
          </RemoteSessionToolButton>
          <RemoteSessionToolButton disabled={disabled} label={`Review${suffix}`}>
            <FileDiff aria-hidden="true" className="size-4" />
          </RemoteSessionToolButton>
        </>
      )}
      {!disabled && isRunning && (
        <SessionPrimaryAction
          controlsBusy={false}
          isStopping={false}
          isUnarchiving={false}
          onStop={() => undefined}
          onUnarchive={() => undefined}
          showStopAction
          showUnarchiveAction={false}
        />
      )}
      <SessionPanelToggle onToggle={onToggleRail} open={railOpen} panel="sidebar" />
      {!compact && <SessionPanelToggle onToggle={() => undefined} open={false} panel="inspector" />}
    </>
  );
}
