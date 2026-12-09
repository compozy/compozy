/**
 * `actions` node. Only the action kinds the host runs render; the rest are absent, not disabled.
 * At most three buttons show, extras fold into an overflow menu, and one action is primary.
 * `url` actions are real `https:` links, `copy` actions copy in place (`$active_draft` resolves
 * to the picked draft variant), and every other kind goes to the host `onAction` callback.
 */
import { ArrowUpRight, Check, Copy, MoreHorizontal } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { Button } from "../../../button";
import { buttonVariants } from "../../../button-variants";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "../../../dropdown-menu";
import { Spinner } from "../../../spinner";
import { resolveActionContent } from "../block-context";
import { BlockIcon } from "../block-icon";
import { isHttpsUrl } from "../block-utils";
import { useBlockActions, useBlockDraft } from "../hooks/use-block-context";
import { useCopyFeedback } from "../hooks/use-copy-feedback";
import type { BlockAction, ExtensionStatus } from "../types";

const MAX_VISIBLE_ACTIONS = 3;

function needsActiveExtension(action: BlockAction): boolean {
  return action.kind === "tool" || action.kind === "handler";
}

function isBlocked(action: BlockAction, status: ExtensionStatus): boolean {
  return status !== "active" && needsActiveExtension(action);
}

interface ActionButtonProps {
  action: BlockAction;
  primary: boolean;
  pending: boolean;
  dimmed: boolean;
  blocked: boolean;
  copied: boolean;
  onTrigger: (action: BlockAction) => void;
}

function ActionButton({
  action,
  primary,
  pending,
  dimmed,
  blocked,
  copied,
  onTrigger,
}: ActionButtonProps) {
  if (action.kind === "url" && action.url) {
    return (
      <a
        className={cn(
          buttonVariants({ variant: primary ? "default" : "link", size: "sm" }),
          !primary && "group/extlink px-2",
          dimmed && "pointer-events-none opacity-50"
        )}
        data-slot="component-block-action"
        href={action.url}
        rel="noopener noreferrer"
        target="_blank"
      >
        {action.icon ? <BlockIcon className="size-3.5" token={action.icon} /> : null}
        <span>{action.title}</span>
        <ArrowUpRight aria-hidden="true" className="size-3.5 text-subtle" />
      </a>
    );
  }

  if (action.kind === "copy") {
    return (
      <Button
        aria-live="polite"
        className={cn(
          copied && "text-success hover:text-success",
          dimmed && "pointer-events-none opacity-50"
        )}
        data-slot="component-block-action"
        onClick={() => onTrigger(action)}
        size="sm"
        type="button"
        variant="ghost"
      >
        {copied ? (
          <Check aria-hidden="true" className="size-3.5 text-success" />
        ) : (
          <Copy aria-hidden="true" className="size-3.5 text-subtle" />
        )}
        <span>{copied ? "Copied" : action.title}</span>
      </Button>
    );
  }

  return (
    <Button
      aria-busy={pending || undefined}
      className={cn(
        "relative",
        pending && "pointer-events-none",
        dimmed && "pointer-events-none opacity-50"
      )}
      data-slot="component-block-action"
      disabled={blocked}
      onClick={() => onTrigger(action)}
      size="sm"
      title={blocked ? "Extension disabled" : undefined}
      type="button"
      variant={action.destructive ? "destructive" : primary ? "default" : "secondary"}
    >
      <span className={cn("inline-flex items-center gap-1.5", pending && "invisible")}>
        {action.icon ? <BlockIcon className="size-3.5" token={action.icon} /> : null}
        <span>{action.title}</span>
      </span>
      {pending ? (
        <span className="absolute inset-0 flex items-center justify-center">
          <Spinner aria-label={`${action.title} in progress`} className="size-3.5" />
        </span>
      ) : null}
    </Button>
  );
}

function OverflowMenu({
  actions,
  status,
  dimmed,
  onTrigger,
}: {
  actions: readonly BlockAction[];
  status: ExtensionStatus;
  dimmed: boolean;
  onTrigger: (action: BlockAction) => void;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label="More actions"
        render={
          <Button
            className={cn(dimmed && "pointer-events-none opacity-50")}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <MoreHorizontal aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-44">
        {actions.map(action => (
          <DropdownMenuItem
            className={cn(action.destructive && "text-destructive focus:text-destructive")}
            disabled={isBlocked(action, status)}
            key={action.id}
            onClick={() => onTrigger(action)}
          >
            {action.kind === "url" ? (
              <ArrowUpRight aria-hidden="true" className="size-3.5" />
            ) : action.kind === "copy" ? (
              <Copy aria-hidden="true" className="size-3.5" />
            ) : (
              <BlockIcon className="size-3.5" token={action.icon} />
            )}
            <span>{action.title}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function ActionsNodeView({ items }: { items: readonly BlockAction[] }) {
  const { available, onAction, feedback, extensionStatus } = useBlockActions();
  const draft = useBlockDraft();
  const { copied, copy } = useCopyFeedback(1400);

  const resolvedId = feedback.status === "resolved" ? feedback.actionId : undefined;
  const pendingId = feedback.status === "pending" ? feedback.actionId : null;
  const runnable: BlockAction[] = [];
  for (const item of items) {
    if (!available.has(item.kind)) continue;
    if (item.kind === "url" && !isHttpsUrl(item.url)) continue;
    if (resolvedId !== undefined && item.id === resolvedId) continue;
    runnable.push(item);
  }
  if (runnable.length === 0 && feedback.status !== "resolved") return null;

  const visible = runnable.slice(0, MAX_VISIBLE_ACTIONS);
  const overflow = runnable.slice(MAX_VISIBLE_ACTIONS);
  const primaryId =
    feedback.status === "resolved"
      ? undefined
      : visible.find(item => item.primary && !item.destructive)?.id;

  const trigger = (action: BlockAction) => {
    const content = resolveActionContent(action, draft);
    if (action.kind === "copy") {
      void copy(action.id, content ?? "");
      return;
    }
    if (action.kind === "url") {
      if (isHttpsUrl(action.url)) window.open(action.url, "_blank", "noopener,noreferrer");
      return;
    }
    if (isBlocked(action, extensionStatus)) return;
    onAction?.({ ...action, content });
  };

  return (
    <div className="flex flex-col gap-2 pt-0.5" data-slot="component-block-actions-group">
      {feedback.status === "resolved" ? (
        <div
          className="flex min-h-6 items-center gap-2 text-meta text-muted-foreground"
          data-slot="component-block-actions-resolved"
          role="status"
        >
          <span className="inline-flex size-4 shrink-0 items-center justify-center rounded-full bg-success-tint text-success">
            <Check aria-hidden="true" className="size-3" />
          </span>
          <span className="min-w-0 truncate text-fg-2">{feedback.summary}</span>
        </div>
      ) : null}
      {visible.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5" data-slot="component-block-actions">
          {visible.map(action => (
            <ActionButton
              action={action}
              blocked={isBlocked(action, extensionStatus)}
              copied={copied === action.id}
              dimmed={pendingId !== null && pendingId !== action.id}
              key={action.id}
              onTrigger={trigger}
              pending={pendingId === action.id}
              primary={primaryId === action.id}
            />
          ))}
          {overflow.length > 0 ? (
            <OverflowMenu
              actions={overflow}
              dimmed={pendingId !== null}
              onTrigger={trigger}
              status={extensionStatus}
            />
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
