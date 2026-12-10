/**
 * `action` and `menu` block renderers (`_dx.md` §Block catalog (v1), US-030).
 * Supports plain execution, host-drawn `ConfirmDialog`, policy-disabled state with visible
 * inline reason, in-flight lock with `<Spinner />`, inline error retry, and `DropdownMenu`.
 */
import { MoreHorizontal, RotateCcw, ShieldOff } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  toast,
} from "@compozy/ui";

import type { CatalogAction } from "./catalog-types";
import { useActionExecution } from "./hooks/use-action-execution";

function mapButtonVariant(tone: CatalogAction["tone"]): "primary" | "secondary" | "destructive" {
  if (tone === "primary") return "primary";
  if (tone === "destructive") return "destructive";
  return "secondary";
}

function InlineConfirmCard({
  action,
  onCancel,
  onConfirm,
}: {
  action: CatalogAction;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  if (!action.confirm) return null;
  return (
    <dialog
      aria-labelledby={`confirm-title-${action.id}`}
      className="static m-0 flex w-full flex-col gap-1.5 rounded-lg border border-line-strong bg-popover p-2.5 text-fg shadow-card"
      data-slot="catalog-inline-confirm"
      open
    >
      <p
        className="m-0 text-small-body font-medium text-fg-strong"
        id={`confirm-title-${action.id}`}
      >
        {action.confirm.title}
      </p>
      <p className="m-0 text-micro leading-snug text-muted-foreground">{action.confirm.body}</p>
      <div className="flex items-center justify-end gap-1.5 pt-0.5">
        <Button onClick={onCancel} size="xs" type="button" variant="secondary">
          Cancel
        </Button>
        <Button
          onClick={onConfirm}
          size="xs"
          type="button"
          variant={action.tone === "destructive" ? "destructive" : "primary"}
        >
          {action.confirm.actionLabel}
        </Button>
      </div>
    </dialog>
  );
}

function DisabledReasonNote({ reason }: { reason?: string }) {
  if (!reason) return null;
  return (
    <p className="m-0 flex items-start gap-1.5 text-micro text-muted-foreground">
      <ShieldOff aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-subtle" />
      <span>{reason}</span>
    </p>
  );
}

function ActionErrorRetry({ error, onRetry }: { error?: string; onRetry: () => void }) {
  if (!error) return null;
  return (
    <div
      className="flex items-center gap-2 rounded-md border border-line bg-destructive-tint px-2.5 py-1.5 text-micro text-destructive"
      role="alert"
    >
      <span className="min-w-0 flex-1">{error}</span>
      <Button onClick={onRetry} size="xs" type="button" variant="secondary">
        <RotateCcw aria-hidden="true" className="size-3" />
        Retry
      </Button>
    </div>
  );
}

/** Wraps a policy-blocked control in a hover tooltip that names the reason. */
function BlockedReasonTooltip({ children, reason }: { children: ReactNode; reason?: string }) {
  if (!reason) return children;
  return (
    <Tooltip>
      <TooltipTrigger render={<span className="inline-flex" />}>{children}</TooltipTrigger>
      <TooltipContent>{reason}</TooltipContent>
    </Tooltip>
  );
}

/** Renders the host confirmation prompt inline, or as a `ConfirmDialog` otherwise. */
function ActionConfirm({
  action,
  inline,
  onConfirm,
  onOpenChange,
  open,
}: {
  action: CatalogAction;
  inline: boolean;
  onConfirm: () => void;
  onOpenChange: (open: boolean) => void;
  open: boolean;
}) {
  if (!action.confirm) return null;
  const confirmAndClose = () => {
    onOpenChange(false);
    onConfirm();
  };
  if (inline) {
    return open ? (
      <InlineConfirmCard
        action={action}
        onCancel={() => onOpenChange(false)}
        onConfirm={confirmAndClose}
      />
    ) : null;
  }
  return (
    <ConfirmDialog
      cancelLabel="Cancel"
      confirmLabel={action.confirm.actionLabel}
      description={action.confirm.body}
      onConfirm={confirmAndClose}
      onOpenChange={onOpenChange}
      open={open}
      title={action.confirm.title}
      tone={action.tone === "destructive" ? "destructive" : "neutral"}
    />
  );
}

export interface ActionButtonProps {
  action: CatalogAction;
  size?: "xs" | "sm" | "default";
  defaultConfirmOpen?: boolean;
  /** Renders the host confirmation prompt inline when open so surrounding forms stay sharp. */
  inlineConfirm?: boolean;
  onRun?: (action: CatalogAction) => void;
  showInlineReason?: boolean;
  className?: string;
}

export function ActionButton({
  action,
  size = "sm",
  defaultConfirmOpen = false,
  inlineConfirm = false,
  onRun,
  showInlineReason = false,
  className,
}: ActionButtonProps) {
  const [confirmOpen, setConfirmOpen] = useState(defaultConfirmOpen);
  const { blocked, disabled, execute, inFlight } = useActionExecution(action, onRun);

  const handleClick = () => {
    if (disabled) return;
    if (action.confirm) {
      setConfirmOpen(true);
      return;
    }
    execute();
  };

  return (
    <div className="inline-flex min-w-0 flex-col items-start gap-1">
      <BlockedReasonTooltip reason={action.disabledReason}>
        <Button
          aria-busy={inFlight || undefined}
          className={className}
          data-action-id={action.id}
          disabled={disabled}
          onClick={handleClick}
          size={size}
          type="button"
          variant={mapButtonVariant(action.tone)}
        >
          {inFlight ? <Spinner className="size-3" /> : null}
          {blocked ? <ShieldOff aria-hidden="true" className="size-3.5" /> : null}
          <span>{action.label}</span>
        </Button>
      </BlockedReasonTooltip>

      {showInlineReason ? <DisabledReasonNote reason={action.disabledReason} /> : null}

      <ActionErrorRetry error={action.error} onRetry={execute} />

      <ActionConfirm
        action={action}
        inline={inlineConfirm}
        onConfirm={execute}
        onOpenChange={setConfirmOpen}
        open={confirmOpen}
      />
    </div>
  );
}

export interface ActionBlockProps {
  action: CatalogAction;
  description?: string;
  defaultConfirmOpen?: boolean;
  onRun?: (action: CatalogAction) => void;
}

/** Described action row whose confirmation, when requested open, renders inline below it. */
function DescribedActionBlock({
  action,
  description,
  defaultConfirmOpen,
  onRun,
}: Required<Pick<ActionBlockProps, "description" | "defaultConfirmOpen">> &
  Pick<ActionBlockProps, "action" | "onRun">) {
  const [inlineOpen, setInlineOpen] = useState(defaultConfirmOpen);
  const { disabled, execute } = useActionExecution(action, onRun);
  const inlineConfirm = Boolean(action.confirm) && defaultConfirmOpen;

  return (
    <div
      className="flex min-w-0 flex-col gap-1.5 border-b border-line-soft pb-2 last:border-b-0 last:pb-0"
      data-slot="catalog-action-block"
    >
      <div className="flex min-w-0 items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <p className="m-0 text-meta leading-snug text-fg">{description}</p>
          <DisabledReasonNote reason={action.disabledReason} />
        </div>
        <div className="shrink-0">
          {inlineConfirm ? (
            <Button
              data-action-id={action.id}
              disabled={disabled}
              onClick={() => setInlineOpen(true)}
              size="xs"
              type="button"
              variant={mapButtonVariant(action.tone)}
            >
              <span>{action.label}</span>
            </Button>
          ) : (
            <ActionButton action={action} onRun={onRun} size="xs" />
          )}
        </div>
      </div>

      {inlineConfirm ? (
        <ActionConfirm
          action={action}
          inline
          onConfirm={execute}
          onOpenChange={setInlineOpen}
          open={inlineOpen}
        />
      ) : null}
    </div>
  );
}

export function ActionBlock({
  action,
  description,
  defaultConfirmOpen = false,
  onRun,
}: ActionBlockProps) {
  if (description) {
    return (
      <DescribedActionBlock
        action={action}
        defaultConfirmOpen={defaultConfirmOpen}
        description={description}
        onRun={onRun}
      />
    );
  }
  return (
    <div className="flex min-w-0 flex-col items-start gap-1" data-slot="catalog-action-block">
      <ActionButton
        action={action}
        defaultConfirmOpen={defaultConfirmOpen}
        inlineConfirm={defaultConfirmOpen}
        onRun={onRun}
        showInlineReason
        size="xs"
      />
    </div>
  );
}

export interface MenuBlockProps {
  label: string;
  items: readonly CatalogAction[];
  iconOnly?: boolean;
  onRun?: (action: CatalogAction) => void;
}

export function MenuBlock({ label, items, iconOnly = false, onRun }: MenuBlockProps) {
  const [pendingConfirm, setPendingConfirm] = useState<CatalogAction | null>(null);

  if (items.length === 0) return null;

  const regularItems = items.filter(item => item.tone !== "destructive");
  const destructiveItems = items.filter(item => item.tone === "destructive");

  const handleSelect = (item: CatalogAction) => {
    if (item.disabledReason || item.inFlight) return;
    if (item.confirm) {
      setPendingConfirm(item);
      return;
    }
    onRun?.(item);
    toast.message(`Ran ${item.label} (${item.tool})`);
  };

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              aria-label={label}
              size={iconOnly ? "icon-sm" : "sm"}
              type="button"
              variant={iconOnly ? "quiet" : "secondary"}
            />
          }
        >
          <MoreHorizontal aria-hidden="true" className="size-4" />
          {iconOnly ? null : <span>{label}</span>}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {regularItems.map(item => (
            <DropdownMenuItem
              disabled={Boolean(item.disabledReason) || Boolean(item.inFlight)}
              key={item.id}
              onClick={() => handleSelect(item)}
            >
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate">{item.label}</span>
                {item.disabledReason ? (
                  <span className="text-micro text-subtle">{item.disabledReason}</span>
                ) : null}
              </span>
            </DropdownMenuItem>
          ))}
          {regularItems.length > 0 && destructiveItems.length > 0 ? (
            <DropdownMenuSeparator />
          ) : null}
          {destructiveItems.map(item => (
            <DropdownMenuItem
              className={cn("text-destructive focus:text-destructive")}
              disabled={Boolean(item.disabledReason) || Boolean(item.inFlight)}
              key={item.id}
              onClick={() => handleSelect(item)}
            >
              {item.label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>

      {pendingConfirm?.confirm ? (
        <ConfirmDialog
          cancelLabel="Cancel"
          confirmLabel={pendingConfirm.confirm.actionLabel}
          description={pendingConfirm.confirm.body}
          onConfirm={() => {
            const chosen = pendingConfirm;
            setPendingConfirm(null);
            onRun?.(chosen);
            toast.message(`Ran ${chosen.label} (${chosen.tool})`);
          }}
          onOpenChange={open => {
            if (!open) setPendingConfirm(null);
          }}
          open
          title={pendingConfirm.confirm.title}
          tone={pendingConfirm.tone === "destructive" ? "destructive" : "neutral"}
        />
      ) : null}
    </>
  );
}
