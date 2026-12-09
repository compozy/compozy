/**
 * `action` and `menu` block renderers (`_dx.md` §Block catalog (v1), US-030).
 * Supports plain execution, host-drawn `ConfirmDialog`, policy-disabled state with visible
 * inline reason, in-flight lock with `<Spinner />`, inline error retry, and `DropdownMenu`.
 */
import { MoreHorizontal, RotateCcw, ShieldOff } from "@compozy/ui/icons";
import { useState } from "react";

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
    <div
      aria-labelledby={`confirm-title-${action.id}`}
      className="flex w-full flex-col gap-1.5 rounded-lg border border-line-strong bg-popover p-2.5 shadow-card"
      data-slot="catalog-inline-confirm"
      role="alertdialog"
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
    </div>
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
  const [localInFlight, setLocalInFlight] = useState(false);

  const inFlight = Boolean(action.inFlight) || localInFlight;
  const blocked = Boolean(action.disabledReason);
  const disabled = blocked || inFlight;

  const execute = () => {
    if (disabled) return;
    setLocalInFlight(true);
    onRun?.(action);
    toast(`Ran ${action.label} (${action.tool})`);
    window.setTimeout(() => setLocalInFlight(false), 320);
  };

  const handleClick = () => {
    if (disabled) return;
    if (action.confirm) {
      setConfirmOpen(true);
      return;
    }
    execute();
  };

  const button = (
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
  );

  return (
    <div className="inline-flex min-w-0 flex-col items-start gap-1">
      {blocked ? (
        <Tooltip>
          <TooltipTrigger render={<span className="inline-flex" tabIndex={0} />}>
            {button}
          </TooltipTrigger>
          <TooltipContent>{action.disabledReason}</TooltipContent>
        </Tooltip>
      ) : (
        button
      )}

      {showInlineReason && action.disabledReason ? (
        <p className="m-0 flex items-start gap-1.5 text-micro text-muted-foreground">
          <ShieldOff aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-subtle" />
          <span>{action.disabledReason}</span>
        </p>
      ) : null}

      {action.error ? (
        <div
          className="flex items-center gap-2 rounded-md border border-line bg-destructive-tint px-2.5 py-1.5 text-micro text-destructive"
          role="alert"
        >
          <span className="min-w-0 flex-1">{action.error}</span>
          <Button onClick={execute} size="xs" type="button" variant="secondary">
            <RotateCcw aria-hidden="true" className="size-3" />
            Retry
          </Button>
        </div>
      ) : null}

      {action.confirm && inlineConfirm && confirmOpen ? (
        <InlineConfirmCard
          action={action}
          onCancel={() => setConfirmOpen(false)}
          onConfirm={() => {
            setConfirmOpen(false);
            execute();
          }}
        />
      ) : null}

      {action.confirm && !inlineConfirm ? (
        <ConfirmDialog
          cancelLabel="Cancel"
          confirmLabel={action.confirm.actionLabel}
          description={action.confirm.body}
          onConfirm={() => {
            setConfirmOpen(false);
            execute();
          }}
          onOpenChange={setConfirmOpen}
          open={confirmOpen}
          title={action.confirm.title}
          tone={action.tone === "destructive" ? "destructive" : "neutral"}
        />
      ) : null}
    </div>
  );
}

export interface ActionBlockProps {
  action: CatalogAction;
  description?: string;
  defaultConfirmOpen?: boolean;
  onRun?: (action: CatalogAction) => void;
}

export function ActionBlock({
  action,
  description,
  defaultConfirmOpen = false,
  onRun,
}: ActionBlockProps) {
  const [inlineOpen, setInlineOpen] = useState(defaultConfirmOpen);
  const [localInFlight, setLocalInFlight] = useState(false);

  if (!description) {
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

  const inFlight = Boolean(action.inFlight) || localInFlight;
  const blocked = Boolean(action.disabledReason);
  const disabled = blocked || inFlight;

  const execute = () => {
    if (disabled) return;
    setLocalInFlight(true);
    onRun?.(action);
    toast(`Ran ${action.label} (${action.tool})`);
    window.setTimeout(() => setLocalInFlight(false), 320);
  };

  return (
    <div
      className="flex min-w-0 flex-col gap-1.5 border-b border-line-soft pb-2 last:border-b-0 last:pb-0"
      data-slot="catalog-action-block"
    >
      <div className="flex min-w-0 items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <p className="m-0 text-meta leading-snug text-fg">{description}</p>
          {action.disabledReason ? (
            <p className="m-0 flex items-start gap-1 text-micro text-muted-foreground">
              <ShieldOff aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-subtle" />
              <span>{action.disabledReason}</span>
            </p>
          ) : null}
        </div>
        <div className="shrink-0">
          {action.confirm && defaultConfirmOpen ? (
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

      {action.confirm && defaultConfirmOpen && inlineOpen ? (
        <InlineConfirmCard
          action={action}
          onCancel={() => setInlineOpen(false)}
          onConfirm={() => {
            setInlineOpen(false);
            execute();
          }}
        />
      ) : null}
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
    toast(`Ran ${item.label} (${item.tool})`);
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
            toast(`Ran ${chosen.label} (${chosen.tool})`);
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
