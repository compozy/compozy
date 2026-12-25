import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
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
import {
  actionDraftVariant,
  isActionAvailable,
  resolveActionContent,
  type BlockActionsValue,
  type BlockDraftValue,
} from "../block-context";
import { BlockIcon } from "../block-icon";
import { isHttpsUrl } from "../block-utils";
import { useBlockActions, useBlockDraft } from "../hooks/use-block-context";
import { useCopyFeedback } from "../hooks/use-copy-feedback";
import type { BlockAction, BlockActionHandler, ExtensionStatus } from "../types";

const MAX_VISIBLE_ACTIONS = 3;

function needsActiveExtension(action: BlockAction): boolean {
  return action.kind === "tool" || action.kind === "handler";
}

function isBlocked(action: BlockAction, status: ExtensionStatus): boolean {
  return status !== "active" && needsActiveExtension(action);
}

const DIMMED_CLASS = "pointer-events-none opacity-50";

interface ActionButtonProps {
  action: BlockAction;
  primary: boolean;
  pending: boolean;
  dimmed: boolean;
  blocked: boolean;
  copied: boolean;
  onTrigger: (action: BlockAction) => void;
}

function UrlActionLink({
  action,
  url,
  primary,
  dimmed,
}: {
  action: BlockAction;
  url: string;
  primary: boolean;
  dimmed: boolean;
}) {
  return (
    <a
      className={cn(
        buttonVariants({ variant: primary ? "default" : "link", size: "sm" }),
        // The label starts on the text edge of the card: 8 px padding and 1 px border go outside.
        !primary && "group/extlink px-2 first:-ml-[9px]",
        dimmed && DIMMED_CLASS
      )}
      data-slot="component-block-action"
      href={url}
      rel="noopener noreferrer"
      target="_blank"
    >
      {action.icon ? <BlockIcon className="size-3.5" token={action.icon} /> : null}
      <span>{action.title}</span>
      <ArrowUpRight aria-hidden="true" className="size-3.5 text-subtle" />
    </a>
  );
}

function CopyActionButton({ action, dimmed, copied, onTrigger }: ActionButtonProps) {
  const locale = useLocale();
  return (
    <Button
      aria-live="polite"
      className={cn(
        "first:-ml-[11px]",
        copied && "text-success hover:text-success",
        dimmed && DIMMED_CLASS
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
      <span>{copied ? m.ui_content_copied({}, { locale }) : action.title}</span>
    </Button>
  );
}

function runButtonVariant(
  action: BlockAction,
  primary: boolean
): "destructive" | "default" | "secondary" {
  if (action.destructive) return "destructive";
  return primary ? "default" : "secondary";
}

function RunActionButton({
  action,
  primary,
  pending,
  dimmed,
  blocked,
  onTrigger,
}: ActionButtonProps) {
  const locale = useLocale();
  return (
    <Button
      aria-busy={pending || undefined}
      className={cn("relative", pending && "pointer-events-none", dimmed && DIMMED_CLASS)}
      data-slot="component-block-action"
      disabled={blocked}
      onClick={() => onTrigger(action)}
      size="sm"
      title={blocked ? m.ui_content_extension_disabled({}, { locale }) : undefined}
      type="button"
      variant={runButtonVariant(action, primary)}
    >
      <span className={cn("inline-flex items-center gap-1.5", pending && "invisible")}>
        {action.icon ? <BlockIcon className="size-3.5" token={action.icon} /> : null}
        <span>{action.title}</span>
      </span>
      {pending ? (
        <span className="absolute inset-0 flex items-center justify-center">
          <Spinner
            aria-label={m.ui_content_in_progress({ title: action.title }, { locale })}
            className="size-3.5"
          />
        </span>
      ) : null}
    </Button>
  );
}

function ActionButton(props: ActionButtonProps) {
  const { action } = props;
  if (action.kind === "url" && action.url) {
    return (
      <UrlActionLink
        action={action}
        dimmed={props.dimmed}
        primary={props.primary}
        url={action.url}
      />
    );
  }
  if (action.kind === "copy") return <CopyActionButton {...props} />;
  return <RunActionButton {...props} />;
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
  const locale = useLocale();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.ui_content_more_actions({}, { locale })}
        render={
          <Button
            className={cn(dimmed && DIMMED_CLASS)}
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

/** Actions the host can run here, minus unsafe links and the action the feedback resolved. */
function runnableActions(
  items: readonly BlockAction[],
  actions: BlockActionsValue,
  resolvedId: string | undefined
): BlockAction[] {
  const runnable: BlockAction[] = [];
  for (const item of items) {
    if (!isActionAvailable(item, actions)) continue;
    if (item.kind === "url" && !isHttpsUrl(item.url)) continue;
    if (resolvedId !== undefined && item.id === resolvedId) continue;
    runnable.push(item);
  }
  return runnable;
}

interface TriggerContext {
  draft: BlockDraftValue;
  extensionStatus: ExtensionStatus;
  copy: (key: string, text: string) => Promise<boolean>;
  onAction?: BlockActionHandler;
}

/** Copies and opens links in the renderer; sends every other runnable kind to the host. */
function triggerAction(action: BlockAction, context: TriggerContext) {
  const content = resolveActionContent(action, context.draft);
  if (action.kind === "copy") {
    void context.copy(action.id, content ?? "");
    return;
  }
  if (action.kind === "url") {
    if (isHttpsUrl(action.url)) window.open(action.url, "_blank", "noopener,noreferrer");
    return;
  }
  if (isBlocked(action, context.extensionStatus)) return;
  const draftVariant = actionDraftVariant(action, context.draft);
  context.onAction?.({ ...action, content }, draftVariant === undefined ? {} : { draftVariant });
}

function ResolvedActionStatus({ summary }: { summary: string }) {
  return (
    <div
      className="flex min-h-6 items-center gap-2 text-meta text-muted-foreground"
      data-slot="component-block-actions-resolved"
      role="status"
    >
      <span className="inline-flex size-4 shrink-0 items-center justify-center rounded-full bg-success-tint text-success">
        <Check aria-hidden="true" className="size-3" />
      </span>
      <span className="min-w-0 truncate text-fg-2">{summary}</span>
    </div>
  );
}

export function ActionsNodeView({ items }: { items: readonly BlockAction[] }) {
  const actions = useBlockActions();
  const { onAction, feedback, extensionStatus } = actions;
  const draft = useBlockDraft();
  const { copied, copy } = useCopyFeedback(1400);

  const resolved = feedback.status === "resolved" ? feedback : null;
  const pendingId = feedback.status === "pending" ? feedback.actionId : null;
  const runnable = runnableActions(items, actions, resolved?.actionId);
  if (runnable.length === 0 && !resolved) return null;

  const visible = runnable.slice(0, MAX_VISIBLE_ACTIONS);
  const overflow = runnable.slice(MAX_VISIBLE_ACTIONS);
  const primaryId = resolved
    ? undefined
    : visible.find(item => item.primary && !item.destructive)?.id;
  const trigger = (action: BlockAction) =>
    triggerAction(action, { draft, extensionStatus, copy, onAction });

  return (
    <div className="flex flex-col gap-2 pt-0.5" data-slot="component-block-actions-group">
      {resolved ? <ResolvedActionStatus summary={resolved.summary} /> : null}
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
