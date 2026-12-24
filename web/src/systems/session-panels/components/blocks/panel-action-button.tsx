import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Spinner,
} from "@compozy/ui";
import { MoreHorizontal, ShieldOff } from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import type { ReactNode } from "react";

import { panelSignalTone } from "../../lib/panel-format";
import type { PanelAction } from "../../types";
import { usePanelActionStatus } from "../../hooks/use-panel-action-status";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

function buttonVariant(tone: string | undefined): "primary" | "secondary" | "destructive" {
  if (tone === "primary") return "primary";
  return panelSignalTone(tone) === "danger" ? "destructive" : "secondary";
}

/**
 * One panel action (ADR-007): a press runs the bound tool once. While it runs the button holds a
 * spinner and refuses a second press. A denied tool reads unavailable with the reason; a failed
 * run shows the error at the action.
 */
export function PanelActionButton({
  action,
  fields,
  size = "xs",
  className,
}: {
  action: PanelAction;
  fields?: () => Record<string, unknown>;
  size?: "xs" | "sm";
  className?: string;
}) {
  const { runAction, actionsDisabled } = usePanelBlockHost();
  const status = usePanelActionStatus(action.id);
  const running = status?.status === "running";
  const denied = status?.status === "denied";
  return (
    <span className={cn("inline-flex min-w-0 max-w-full flex-col items-start gap-1", className)}>
      <Button
        aria-busy={running || undefined}
        className={cn(
          "h-auto max-w-full py-1 wrap-anywhere whitespace-normal",
          size === "sm" ? "min-h-button-sm" : "min-h-button-xs"
        )}
        data-action-id={action.id}
        data-testid={`panel-action-${action.id}`}
        disabled={running || denied || actionsDisabled}
        onClick={() => void runAction(action, { fields: fields?.() })}
        size={size}
        type="button"
        variant={buttonVariant(action.tone)}
      >
        {running ? <Spinner className="size-3" /> : null}
        {denied ? <ShieldOff aria-hidden="true" className="size-3.5" /> : null}
        <span>{action.label}</span>
      </Button>
      <PanelActionNote actionId={action.id} />
    </span>
  );
}

/** The reason under an action that is unavailable or that failed. */
export function PanelActionNote({ actionId }: { actionId: string }) {
  const status = usePanelActionStatus(actionId);
  if (!status || status.status === "running") return null;
  const denied = status.status === "denied";
  return (
    <span
      className={cn(
        "flex min-w-0 items-start gap-1 text-micro leading-snug wrap-anywhere",
        denied ? "text-muted-foreground" : "text-destructive"
      )}
      data-testid={`panel-action-${actionId}-${denied ? "denied" : "error"}`}
      role={denied ? undefined : "alert"}
    >
      {denied ? <ShieldOff aria-hidden="true" className="mt-0.5 size-3 shrink-0" /> : null}
      <span>{status.message}</span>
    </span>
  );
}

/** A menu of panel actions; danger actions sit last, after a separator. */
export function PanelActionMenu({
  items,
  label,
  iconOnly = false,
  trailing,
  notes = true,
  defaultOpen,
}: {
  items: readonly PanelAction[];
  label: string;
  iconOnly?: boolean;
  trailing?: ReactNode;
  /** False when the caller draws the note of each action, for example below a row of buttons. */
  notes?: boolean;
  /** For a story: the menu is open. */
  defaultOpen?: boolean;
}) {
  const { actions, runAction } = usePanelBlockHost();
  const byAction = useSelector(actions, snapshot => snapshot.context.byAction);
  if (items.length === 0 && !trailing) return null;
  const regular = items.filter(item => panelSignalTone(item.tone) !== "danger");
  const danger = items.filter(item => panelSignalTone(item.tone) === "danger");
  const blocked = (item: PanelAction) => {
    const status = byAction[item.id];
    return status?.status === "running" || status?.status === "denied";
  };
  const item = (entry: PanelAction) => (
    <DropdownMenuItem
      className={cn(panelSignalTone(entry.tone) === "danger" && "text-destructive")}
      data-testid={`panel-action-${entry.id}`}
      disabled={blocked(entry)}
      key={entry.id}
      onClick={() => void runAction(entry)}
    >
      {entry.label}
    </DropdownMenuItem>
  );
  return (
    <span className="inline-flex flex-col items-start gap-1">
      <DropdownMenu defaultOpen={defaultOpen}>
        <DropdownMenuTrigger
          render={
            <Button
              aria-label={label}
              size={iconOnly ? "icon-xs" : "xs"}
              type="button"
              variant={iconOnly ? "quiet" : "secondary"}
            />
          }
        >
          <MoreHorizontal aria-hidden="true" className="size-3.5" />
          {iconOnly ? null : <span>{label}</span>}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {trailing ? (
            <>
              {items.map(item)}
              {trailing}
            </>
          ) : (
            <>
              {regular.map(item)}
              {regular.length > 0 && danger.length > 0 ? <DropdownMenuSeparator /> : null}
              {danger.map(item)}
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {notes ? items.map(entry => <PanelActionNote actionId={entry.id} key={entry.id} />) : null}
    </span>
  );
}
