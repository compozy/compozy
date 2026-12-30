import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Pin, TriangleAlert } from "@compozy/ui/icons";

import { Button, cn, Icon, KindIcon, providerKindIconRegistry, Spinner } from "@compozy/ui";

import { describeProviderUsageRow } from "../lib/account-status";
import type { ProviderUsageRowAction } from "../lib/status";
import { signInName, type ProviderUsageRowModel } from "../lib/view-model";

export interface ProviderUsageBlockedRowProps {
  row: ProviderUsageRowModel;
  name?: string;
  now: number;
  isMacHost: boolean;
  remoteClient?: boolean;
  /** Absent while nothing can act: the reason stays and its button goes. */
  onAction?: (providerId: string, action: ProviderUsageRowAction) => void;
  pending?: boolean;
  /** Only says so: the options menu of the panel has the action. */
  pinned?: boolean;
  className?: string;
}

/** A sign-in without numbers: the reason, and its one step when there is one. It does not open. */
export function ProviderUsageBlockedRow({
  row,
  name,
  now,
  isMacHost,
  remoteClient,
  onAction,
  pending = false,
  pinned = false,
  className,
}: ProviderUsageBlockedRowProps) {
  const locale = useLocale();
  const { target } = row;
  const status = describeProviderUsageRow(row, { now, isMacHost, remoteClient }, locale);
  if (!status) return null;
  const { action, note, text, warn } = status;
  const shownName = name ?? signInName(row);
  return (
    <div
      className={cn("flex min-w-0 items-center gap-3 px-4 py-3", className)}
      data-provider={row.providerId}
      data-row={row.id}
      data-slot="provider-usage-row"
      data-status={target.status}
    >
      <KindIcon
        aria-hidden="true"
        className="size-5.5"
        kind={row.family}
        registry={providerKindIconRegistry}
        tone="default"
      />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate text-body font-medium text-fg">{shownName}</span>
          {pinned ? (
            <>
              <Icon
                aria-hidden="true"
                as={Pin}
                className="size-3 text-muted-foreground"
                data-slot="provider-usage-pin"
              />
              <span className="sr-only">{m.web_core_usage_pinned({}, { locale })}</span>
            </>
          ) : null}
        </span>
        <span className="flex min-w-0 items-start gap-1 text-meta text-pretty text-muted-foreground">
          {warn ? (
            <TriangleAlert aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-warning" />
          ) : null}
          <span className={cn("min-w-0 wrap-anywhere", warn && "text-fg-2")}>{text}</span>
        </span>
        {note ? (
          <span className="text-meta text-pretty wrap-anywhere text-muted-foreground">{note}</span>
        ) : null}
      </span>
      {action && onAction ? (
        <Button
          aria-busy={pending || undefined}
          aria-label={`${action.label}, ${shownName}`}
          className="border-line-strong"
          disabled={pending}
          onClick={() => onAction(row.providerId, action.kind)}
          size="sm"
          variant="outline"
        >
          {pending ? <Spinner aria-hidden="true" className="size-3" /> : null}
          {action.label}
        </Button>
      ) : null}
    </div>
  );
}
