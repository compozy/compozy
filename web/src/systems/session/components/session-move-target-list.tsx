import { cn, RadioCardGroup, type RadioCardGroupOption } from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";

import type { SessionMoveTargetRow } from "../lib/session-move-view";

export interface SessionMoveTargetListProps {
  targets: readonly SessionMoveTargetRow[];
  selectedId: string | null;
  onSelect: (computerId: string) => void;
  /** Locks every row while a move starts. */
  disabled?: boolean;
  "aria-label"?: string;
  className?: string;
}

/** Rows that can take the session come first; rows that cannot stay visible after them. */
export function orderSessionMoveTargets(
  targets: readonly SessionMoveTargetRow[]
): SessionMoveTargetRow[] {
  return [...targets].sort((a, b) => Number(a.refusal !== null) - Number(b.refusal !== null));
}

function TargetTitle({ target }: { target: SessionMoveTargetRow }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <ComputerPlatformIcon
        className="size-4 shrink-0"
        iconKind={target.iconKind}
        platform={target.platform}
        size="sm"
        tone="muted"
      />
      <span className="truncate">{target.name}</span>
      {target.isThisComputer ? (
        <span className="shrink-0 text-eyebrow font-normal text-subtle">This computer</span>
      ) : null}
    </span>
  );
}

function TargetDescription({ target }: { target: SessionMoveTargetRow }) {
  if (target.refusal !== null) {
    return <span className="block pl-6 text-muted-foreground">{target.refusal}</span>;
  }
  if (target.projectPath === null) {
    return <span className="block pl-6 text-muted-foreground">No project yet</span>;
  }
  return (
    <span className="block truncate pl-6 font-mono text-mono-id text-subtle">
      {target.projectPath}
    </span>
  );
}

/**
 * The computers a session can continue on, as one radio group: mark, name, status, and the project
 * path or the reason the row cannot be chosen. Arrow keys move between the rows that can.
 * The move dialog and the agent's move card share this list, so a row reads the same in both.
 */
export function SessionMoveTargetList({
  targets,
  selectedId,
  onSelect,
  disabled = false,
  "aria-label": ariaLabel = "Computer",
  className,
}: SessionMoveTargetListProps) {
  const options = orderSessionMoveTargets(targets).map<RadioCardGroupOption<string>>(target => {
    const unavailable = target.refusal !== null;
    return {
      value: target.computerId,
      title: <TargetTitle target={target} />,
      description: <TargetDescription target={target} />,
      badge: <ComputerStatusChip status={target.status} />,
      disabled: unavailable,
      className: cn(
        "gap-1 px-3.5 py-3",
        unavailable && "cursor-default opacity-70 shadow-none hover:bg-card"
      ),
      "data-testid": `session-move-target-${target.computerId}`,
    };
  });
  return (
    <RadioCardGroup
      aria-label={ariaLabel}
      className={className}
      data-testid="session-move-target-list"
      disabled={disabled}
      onValueChange={onSelect}
      options={options}
      value={selectedId}
    />
  );
}
