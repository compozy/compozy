import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, Sparkles, TriangleAlert } from "@compozy/ui/icons";
import type { MouseEvent, ReactNode } from "react";

import { Button, cn, CommandItem, Spinner, StatusDot } from "@compozy/ui";

import type { ComputerFixture } from "../mocks/remote-computers-fixtures";
import { ComputerLoadMeter } from "./computer-load-meter";
import { ComputerPlatformIcon } from "./computer-platform-icon";

function routeShortLabel(computer: ComputerFixture, locale: Locale = getLocale()): string {
  if (computer.status === "connecting") return m.computers_connecting({}, { locale });
  if (computer.status === "offline")
    return m.computers_offline_last_seen_last_connected_label(
      {
        last_connected_label: computer.lastConnectedLabel,
      },
      { locale }
    );
  if (computer.status === "incompatible")
    return m.computers_incompatible_version({ version: computer.version }, { locale });
  if (computer.status === "needs_pro") return m.computers_needs_pro_plan({}, { locale });
  if (computer.status === "needs_attention") return m.computers_needs_attention({}, { locale });
  return computer.routeInUse?.label ?? m.computers_connected({}, { locale });
}

function handleInlineAction(event: MouseEvent<HTMLButtonElement>, callback?: () => void) {
  event.preventDefault();
  event.stopPropagation();
  callback?.();
}

const STATUS_TONES = {
  connected: "success",
  connecting: "faint",
  offline: "faint",
  needs_attention: "warning",
  needs_pro: "brand",
  incompatible: "warning",
  disabled: "faint",
} as const;

function ComputerItemDetails({
  computer,
  dimmed,
  reconnecting,
}: {
  computer: ComputerFixture;
  dimmed: boolean;
  reconnecting: boolean;
}) {
  const locale = useLocale();

  return (
    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
      <span
        className={cn(
          "flex items-center gap-1.5 text-small-body font-medium",
          dimmed ? "text-muted-foreground" : "text-fg"
        )}
      >
        <span className="min-w-0 wrap-anywhere">{computer.name}</span>
        {computer.status === "needs_attention" && (
          <TriangleAlert
            aria-label={
              computer.attentionReason?.summary ?? m.computers_needs_attention({}, { locale })
            }
            className="size-3 shrink-0 text-warning"
          />
        )}
      </span>
      <span className="flex items-center gap-1.5 text-eyebrow text-muted-foreground">
        {computer.status === "connecting" || reconnecting ? (
          <Spinner aria-hidden="true" className="size-3 shrink-0" />
        ) : (
          <StatusDot size="sm" tone={STATUS_TONES[computer.status]} />
        )}
        <span className="min-w-0 wrap-anywhere">
          {reconnecting
            ? m.computers_reconnecting({}, { locale })
            : routeShortLabel(computer, locale)}
        </span>
      </span>
    </span>
  );
}

export interface RunOnComputerItemProps {
  computer: ComputerFixture;
  selected: boolean;
  reconnecting: boolean;
  highlightReconnect: boolean;
  testIdPrefix: string;
  onSelect: (computerId: string) => void;
  onReconnect?: (computerId: string) => void;
  onUpgrade?: (computerId: string) => void;
  /** Replaces the load meter on a reachable computer, e.g. a session count in a filter. */
  trailing?: ReactNode;
}

function ComputerItemAction({
  computer,
  highlightReconnect,
  reconnecting,
  onReconnect,
  onUpgrade,
  trailing,
}: Pick<
  RunOnComputerItemProps,
  "computer" | "highlightReconnect" | "reconnecting" | "onReconnect" | "onUpgrade" | "trailing"
>) {
  const locale = useLocale();

  if (computer.status === "connected" || computer.status === "needs_attention") {
    return trailing ?? <ComputerLoadMeter computerName={computer.name} load={computer.load} />;
  }
  if (computer.status === "offline" && onReconnect) {
    return (
      <Button
        aria-description={computer.name}
        className="h-6 px-2 text-badge"
        disabled={reconnecting}
        onClick={event => handleInlineAction(event, () => onReconnect(computer.id))}
        size="xs"
        type="button"
        variant={highlightReconnect || reconnecting ? "secondary" : "outline"}
      >
        {reconnecting ? (
          <Spinner aria-hidden="true" className="size-3" />
        ) : (
          <RefreshCw aria-hidden="true" className="size-3" />
        )}
        {reconnecting
          ? m.computers_reconnecting_9({}, { locale })
          : m.computers_reconnect({}, { locale })}
      </Button>
    );
  }
  if (computer.status !== "needs_pro" || !onUpgrade) return null;
  return (
    <Button
      aria-description={computer.name}
      className="pointer-events-auto h-6 px-2 text-badge"
      onClick={event => handleInlineAction(event, () => onUpgrade(computer.id))}
      size="xs"
      type="button"
      variant="secondary"
    >
      <Sparkles aria-hidden="true" className="size-3" />
      {m.computers_upgrade({}, { locale })}
    </Button>
  );
}

/** One remote computer row inside `RunOnPicker`: status, load meter, inline Reconnect or Upgrade. */
export function RunOnComputerItem({
  computer,
  selected,
  reconnecting,
  highlightReconnect,
  testIdPrefix,
  onSelect,
  onReconnect,
  onUpgrade,
  trailing,
}: RunOnComputerItemProps) {
  const isBlocked = computer.status === "needs_pro" || computer.status === "incompatible";
  const dimmed = isBlocked || computer.status === "offline";

  return (
    <CommandItem
      className="items-center gap-2.5 py-1.5 data-[disabled=true]:opacity-100"
      data-checked={selected ? "true" : "false"}
      data-computer-status={computer.status}
      data-testid={`${testIdPrefix}-item-${computer.id}`}
      disabled={isBlocked}
      onSelect={() => {
        if (isBlocked) return;
        onSelect(computer.id);
      }}
      value={`${computer.name} ${computer.status} ${computer.routeInUse?.label ?? ""}`}
    >
      <ComputerPlatformIcon
        className={cn("size-4 shrink-0", dimmed && "opacity-60")}
        iconKind={computer.iconKind}
        platform={computer.platform}
        size="sm"
        tone="muted"
      />

      <ComputerItemDetails computer={computer} dimmed={dimmed} reconnecting={reconnecting} />

      <span className="flex shrink-0 items-center gap-1.5">
        <ComputerItemAction
          computer={computer}
          highlightReconnect={highlightReconnect}
          onReconnect={onReconnect}
          onUpgrade={onUpgrade}
          reconnecting={reconnecting}
          trailing={trailing}
        />
      </span>
    </CommandItem>
  );
}
