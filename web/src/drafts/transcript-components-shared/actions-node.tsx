/**
 * `actions` node renderer for `ComponentBlockView` (visualization-map §3.5 & §3.8).
 *
 * Rules enforced:
 * - Owner-bound actions (`tool`, `navigate`, `prompt_session`, `handler`) are absent when the
 *   extension is inactive or removed; self-contained `url` and `copy` actions remain (US-006.EC-1,
 *   US-011.AC-1/AC-2).
 * - At most 1 primary button (`variant="default"`) and at most 3 visible buttons; extras fold into
 *   an overflow `DropdownMenu`.
 * - External `url` actions use `Button variant="link"` + `ArrowUpRight`.
 * - `copy` actions draw the check and revert after ~1.4 s.
 * - Pending action keeps its exact width with a 14 px spinner while siblings dim.
 * - Resolved action shows a calm one-line record with a drawn check while keeping remaining valid
 *   actions accessible.
 */
import { ArrowUpRight, Check, Copy, MoreHorizontal } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import {
  Button,
  CopyIconButton,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Spinner,
  cn,
  toast,
} from "@compozy/ui";

import { TranscriptTokenIcon } from "./extension-mark";
import type {
  ComponentActionFeedback,
  ExtensionLifecycleStatus,
  TranscriptAction,
} from "./types";
import { useActiveDraft } from "./viz/draft-node";

const MAX_VISIBLE_ACTIONS = 3;
const COPY_RESET_MS = 1400;

function isRunnableAction(
  action: TranscriptAction,
  extensionStatus: ExtensionLifecycleStatus
): boolean {
  if (extensionStatus === "inactive" || extensionStatus === "removed") {
    return action.kind === "url" || action.kind === "copy";
  }
  return true;
}

/** Drawn-check SVG matching AffectUI's quiet check animation (zero hex; currentColor only). */
function DrawnCheckIcon({ className }: { className?: string }) {
  return (
    <svg
      aria-hidden="true"
      className={cn("size-3.5 shrink-0", className)}
      fill="none"
      stroke="currentColor"
      strokeLinecap="round"
      strokeLinejoin="round"
      strokeWidth="1.75"
      viewBox="0 0 16 16"
    >
      <path className="tcb-check-path" d="M3.5 8.5 6.5 11.5 12.5 4.5" pathLength={1} />
    </svg>
  );
}

function CopyActionButton({
  action,
  dimmed,
}: {
  action: TranscriptAction;
  dimmed: boolean;
}) {
  const [copied, setCopied] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const draftCtx = useActiveDraft();
  const content =
    action.content === "$active_draft" && draftCtx?.activeBody
      ? draftCtx.activeBody
      : (action.content ?? "");

  useEffect(
    () => () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    },
    []
  );

  // Icon-only copy actions reuse `@compozy/ui`'s `CopyIconButton` directly.
  if (!action.title.trim()) {
    return (
      <CopyIconButton
        className={cn("text-subtle hover:text-fg", dimmed && "pointer-events-none opacity-50")}
        copyLabel="Copy"
        size="icon-sm"
        value={content}
      />
    );
  }

  const handleCopy = async () => {
    try {
      await navigator.clipboard?.writeText(content);
    } catch {
      // Prototype canvases may run without clipboard permission; still show feedback.
    }
    setCopied(true);
    if (timerRef.current) clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => setCopied(false), COPY_RESET_MS);
  };

  return (
    <Button
      aria-live="polite"
      className={cn(
        "transition-[color,background-color,opacity] duration-fast ease-out",
        copied && "text-success hover:text-success",
        dimmed && "pointer-events-none opacity-50"
      )}
      onClick={() => void handleCopy()}
      size="sm"
      type="button"
      variant="ghost"
    >
      {copied ? (
        <DrawnCheckIcon className="text-success" />
      ) : (
        <Copy aria-hidden="true" className="size-3.5 text-subtle" />
      )}
      <span>{copied ? "Copied" : action.title}</span>
    </Button>
  );
}

function ActionButton({
  action,
  isPrimary,
  isPending,
  dimmed,
  onTrigger,
}: {
  action: TranscriptAction;
  isPrimary: boolean;
  isPending: boolean;
  dimmed: boolean;
  onTrigger: (action: TranscriptAction) => void;
}) {
  if (action.kind === "copy") {
    return <CopyActionButton action={action} dimmed={dimmed} />;
  }

  if (action.kind === "url" && !isPrimary) {
    return (
      <Button
        className={cn(
          "group/extlink px-2 text-muted-foreground hover:text-fg",
          dimmed && "pointer-events-none opacity-50"
        )}
        onClick={() => onTrigger(action)}
        size="sm"
        type="button"
        variant="link"
      >
        <span>{action.title}</span>
        <ArrowUpRight
          aria-hidden="true"
          className="size-3.5 text-subtle transition-transform duration-fast ease-out group-hover/extlink:translate-x-0.5 group-hover/extlink:-translate-y-0.5 group-hover/extlink:text-fg"
        />
      </Button>
    );
  }

  const variant = action.destructive
    ? "destructive"
    : isPrimary
      ? "default"
      : "secondary";

  return (
    <Button
      aria-busy={isPending || undefined}
      className={cn(
        "relative",
        isPending && "pointer-events-none",
        dimmed && "pointer-events-none opacity-50"
      )}
      onClick={() => onTrigger(action)}
      size="sm"
      type="button"
      variant={variant}
    >
      <span className={cn("inline-flex items-center gap-1.5", isPending && "invisible")}>
        {action.icon ? <TranscriptTokenIcon className="size-3.5" token={action.icon} /> : null}
        <span>{action.title}</span>
        {action.kind === "url" ? <ArrowUpRight aria-hidden="true" className="size-3.5" /> : null}
      </span>
      {isPending ? (
        <span className="absolute inset-0 flex items-center justify-center">
          <Spinner aria-label={`${action.title} in progress`} className="size-3.5" />
        </span>
      ) : null}
    </Button>
  );
}

export interface ActionsNodeViewProps {
  items: readonly TranscriptAction[];
  extensionStatus: ExtensionLifecycleStatus;
  feedback?: ComponentActionFeedback;
  /** Return `true` to handle the action; otherwise built-in draft feedback runs. */
  onAction?: (action: TranscriptAction) => boolean | void;
}

export function ActionsNodeView({
  items,
  extensionStatus,
  feedback: controlledFeedback,
  onAction,
}: ActionsNodeViewProps) {
  const [localFeedback, setLocalFeedback] = useState<ComponentActionFeedback>({ status: "idle" });
  const draftCtx = useActiveDraft();
  const feedback = controlledFeedback ?? localFeedback;

  const runnable = items.filter(item => isRunnableAction(item, extensionStatus));
  if (runnable.length === 0) return null;

  const resolvedActionId = feedback.status === "resolved" ? feedback.actionId : undefined;
  const remaining =
    feedback.status === "resolved"
      ? runnable.filter(item =>
          resolvedActionId ? item.id !== resolvedActionId : item.kind === "url" || item.kind === "copy"
        )
      : runnable;

  const visible = remaining.slice(0, MAX_VISIBLE_ACTIONS);
  const overflow = remaining.slice(MAX_VISIBLE_ACTIONS);
  const pendingActionId = feedback.status === "pending" ? feedback.actionId : null;
  let primaryClaimed = false;

  const handleTrigger = (rawAction: TranscriptAction) => {
    const action: TranscriptAction =
      rawAction.content === "$active_draft" && draftCtx?.activeBody
        ? {
            ...rawAction,
            content: draftCtx.activeLabel
              ? `Publish this ${draftCtx.activeLabel} draft:\n\n${draftCtx.activeBody}`
              : draftCtx.activeBody,
          }
        : rawAction;
    if (onAction?.(action) === true) {
      return;
    }
    if (action.kind === "url") {
      toast.info(`Opened ${action.title}`);
      return;
    }
    if (action.kind === "tool" || action.kind === "handler") {
      setLocalFeedback({ status: "pending", actionId: action.id });
      window.setTimeout(() => {
        setLocalFeedback({
          status: "resolved",
          actionId: action.id,
          summary: `${action.title} started`,
          timestamp: "just now",
        });
      }, 900);
      return;
    }
    if (action.kind === "prompt_session") {
      toast.info(`Previewing message: "${action.title}"`);
      return;
    }
    toast.info(action.title);
  };

  return (
    <div className="flex flex-col gap-2 pt-0.5" data-slot="component-block-actions-group">
      {feedback.status === "resolved" ? (
        <div
          className="tcb-action-morph flex min-h-6 items-center gap-2 text-meta text-muted-foreground"
          data-slot="component-block-actions-resolved"
          role="status"
        >
          <span className="inline-flex size-4 shrink-0 items-center justify-center rounded-full bg-success-tint text-success">
            <DrawnCheckIcon className="size-3" />
          </span>
          <span className="min-w-0 truncate text-fg-2">{feedback.summary}</span>
          {feedback.timestamp ? (
            <span className="shrink-0 text-subtle">· {feedback.timestamp}</span>
          ) : null}
        </div>
      ) : null}
      {visible.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5" data-slot="component-block-actions">
          {visible.map(action => {
            const isPrimary =
              feedback.status !== "resolved" &&
              Boolean(action.primary) &&
              !primaryClaimed &&
              !action.destructive;
            if (isPrimary) primaryClaimed = true;
            const isPending = pendingActionId === action.id;
            const dimmed = pendingActionId !== null && !isPending;
            return (
              <ActionButton
                action={action}
                dimmed={dimmed}
                isPending={isPending}
                isPrimary={isPrimary}
                key={action.id}
                onTrigger={handleTrigger}
              />
            );
          })}
          {overflow.length > 0 ? (
            <DropdownMenu>
              <DropdownMenuTrigger
                aria-label="More actions"
                render={
                  <Button
                    className={cn(pendingActionId !== null && "pointer-events-none opacity-50")}
                    size="icon-sm"
                    type="button"
                    variant="quiet"
                  />
                }
              >
                <MoreHorizontal aria-hidden="true" className="size-3.5" />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" className="min-w-44">
                {overflow.map(action => (
                  <DropdownMenuItem
                    className={cn(action.destructive && "text-destructive focus:text-destructive")}
                    key={action.id}
                    onClick={() => handleTrigger(action)}
                  >
                    {action.kind === "url" ? (
                      <ArrowUpRight aria-hidden="true" className="size-3.5" />
                    ) : action.kind === "copy" ? (
                      <Copy aria-hidden="true" className="size-3.5" />
                    ) : (
                      <Check aria-hidden="true" className="size-3.5 opacity-0" />
                    )}
                    <span>{action.title}</span>
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
