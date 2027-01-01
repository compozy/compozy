import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Scale } from "@compozy/ui/icons";

import { cn, CommandItem, CommandSelectGroup, Spinner, StatusDot } from "@compozy/ui";

import type { ComputerFixture, LocalComputerFixture } from "../lib/remote-computers-types";
import { ComputerLoadMeter } from "./computer-load-meter";
import { ComputerPlatformIcon } from "./computer-platform-icon";

export interface RunOnTriggerSummary {
  kind: "auto" | "local" | "remote";
  name: string;
  suffix?: string;
  degraded?: "offline" | "connecting" | "warning" | "pro";
  computer?: ComputerFixture;
}

export interface RunOnAutoSummary {
  computerId: string;
  computerName: string;
  reason: string;
}

function suffixToneClass(degraded: RunOnTriggerSummary["degraded"]): string {
  if (degraded === "warning") return "text-warning";
  if (degraded === "pro") return "text-brand";
  return "text-muted-foreground";
}

function RunOnTriggerIcon({
  current,
  localComputer,
}: {
  current: RunOnTriggerSummary;
  localComputer: LocalComputerFixture;
}) {
  if (current.kind === "auto") {
    return (
      <Scale
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0",
          current.degraded === "warning" ? "text-warning" : "text-subtle"
        )}
      />
    );
  }
  const source = current.kind === "local" ? localComputer : current.computer;
  return (
    <ComputerPlatformIcon
      className="size-3.5 shrink-0"
      iconKind={source?.iconKind}
      platform={source?.platform}
      size="sm"
      tone="muted"
    />
  );
}

export function RunOnTriggerInner({
  current,
  localComputer,
  showRunOnLabel,
}: {
  current: RunOnTriggerSummary;
  localComputer: LocalComputerFixture;
  showRunOnLabel: boolean;
}) {
  const locale = useLocale();

  return (
    <span className="flex min-w-0 flex-1 items-center gap-1.5 text-left">
      <RunOnTriggerIcon current={current} localComputer={localComputer} />
      {showRunOnLabel ? (
        <span className="shrink-0 text-muted-foreground">{m.computers_run_on({}, { locale })}</span>
      ) : null}
      <span className="truncate font-medium text-fg">{current.name}</span>
      {current.suffix ? (
        <span
          className={cn(
            "inline-flex items-center gap-1 text-eyebrow",
            current.kind === "auto" && !current.degraded ? "min-w-0" : "shrink-0",
            suffixToneClass(current.degraded)
          )}
        >
          {current.degraded === "connecting" ? (
            <Spinner aria-hidden="true" className="size-3" />
          ) : null}
          {current.kind !== "auto" ? <span aria-hidden="true">·</span> : null}
          <span className="truncate">{current.suffix}</span>
        </span>
      ) : null}
    </span>
  );
}

function autoDescription(
  selected: boolean,
  autoLoading: boolean,
  autoResolution: RunOnAutoSummary | null,
  locale: Locale
): string {
  // The daemon selects a computer only after the operator selects Auto.
  if (!selected) return m.computers_auto_description({}, { locale });
  if (autoLoading) return m.computers_checking_eligible_computers({}, { locale });
  if (autoResolution) return autoResolution.reason;
  return m.computers_no_computer_can_run_this_project_9({}, { locale });
}

function RunOnAutoItem({
  selected,
  autoLoading,
  autoResolution,
  testId,
  onSelect,
}: {
  selected: boolean;
  autoLoading: boolean;
  autoResolution: RunOnAutoSummary | null;
  testId: string;
  onSelect: () => void;
}) {
  const locale = useLocale();

  const healthy = !selected || Boolean(autoResolution || autoLoading);
  return (
    <CommandItem
      className="items-center gap-2.5 py-1.5"
      data-checked={selected ? "true" : "false"}
      data-testid={`${testId}-item-auto`}
      onSelect={onSelect}
      value={m.computers_auto_load_balancing_value(
        { value: String(autoResolution?.computerName ?? "") },
        { locale }
      )}
    >
      <Scale
        aria-hidden="true"
        className={cn("size-4 shrink-0", healthy ? "text-subtle" : "text-warning")}
      />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex items-center gap-1.5 text-small-body font-medium text-fg">
          <span>{m.computers_auto({}, { locale })}</span>
          {autoLoading ? <Spinner aria-hidden="true" className="size-3" /> : null}
          {!autoLoading && autoResolution ? (
            <span className="min-w-0 font-normal wrap-anywhere text-muted-foreground">
              → {autoResolution.computerName}
            </span>
          ) : null}
        </span>
        <span
          className={cn(
            "wrap-anywhere text-eyebrow",
            healthy ? "text-muted-foreground" : "text-warning"
          )}
        >
          {autoDescription(selected, autoLoading, autoResolution, locale)}
        </span>
      </span>
    </CommandItem>
  );
}

export function RunOnDefaultGroup({
  showAuto,
  localComputer,
  value,
  autoResolution,
  autoLoading,
  testId,
  onSelect,
}: {
  showAuto: boolean;
  localComputer: LocalComputerFixture;
  value: string;
  autoResolution: RunOnAutoSummary | null;
  autoLoading: boolean;
  testId: string;
  onSelect: (next: "auto" | "local") => void;
}) {
  const locale = useLocale();

  if (!showAuto && !localComputer.localRunAgents) {
    return null;
  }

  return (
    <CommandSelectGroup heading={m.computers_default({}, { locale })}>
      {showAuto ? (
        <RunOnAutoItem
          autoLoading={autoLoading}
          autoResolution={autoResolution}
          onSelect={() => onSelect("auto")}
          selected={value === "auto"}
          testId={testId}
        />
      ) : null}

      {localComputer.localRunAgents ? (
        <CommandItem
          className="items-center gap-2.5 py-1.5"
          data-checked={value === "local" ? "true" : "false"}
          data-testid={`${testId}-item-local`}
          onSelect={() => onSelect("local")}
          value={m.computers_this_computer_name_local({ name: localComputer.name }, { locale })}
        >
          <ComputerPlatformIcon
            className="size-4 shrink-0"
            iconKind={localComputer.iconKind}
            platform={localComputer.platform}
            size="sm"
            tone="muted"
          />
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="truncate text-small-body font-medium text-fg">
              {m.computers_this_computer({}, { locale })}
            </span>
            <span className="flex items-center gap-1.5 text-eyebrow text-muted-foreground">
              <StatusDot size="sm" tone="success" />
              <span className="min-w-0 wrap-anywhere">{localComputer.name}</span>
            </span>
          </span>
          <ComputerLoadMeter computerName={localComputer.name} load={localComputer.load} />
        </CommandItem>
      ) : null}
    </CommandSelectGroup>
  );
}
