import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown, Plus } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import {
  Button,
  cn,
  CommandEmpty,
  CommandList,
  CommandSelect,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
  CommandSeparator,
} from "@compozy/ui";

import type { ComputerFixture, LocalComputerFixture } from "../mocks/remote-computers-fixtures";
import { RunOnComputerItem } from "./run-on-picker-item";
import { handlePickerButtonKeyDown, isTypeAheadKey } from "./run-on-picker-keys";
import {
  RunOnDefaultGroup,
  RunOnTriggerInner,
  type RunOnTriggerSummary,
} from "./run-on-picker-parts";

export type RunOnTarget = "local" | "auto" | (string & {});

export interface AutoResolutionSummary {
  computerId: string;
  computerName: string;
  /** Plain-language explanation of why Auto selected this computer. */
  reason: string;
}

export interface RunOnPickerProps {
  /** Local machine state; when `localRunAgents` is false, "This computer" is omitted. */
  localComputer: LocalComputerFixture;
  /** Enabled remote computers visible in the picker. */
  computers: readonly ComputerFixture[];
  /** Selected target: `"local"`, `"auto"`, or a computer `id`. */
  value: RunOnTarget;
  onChange: (next: RunOnTarget) => void;
  /** Whether load balancing is enabled (required for `Auto`). */
  loadBalancingEnabled?: boolean;
  /** Set to `false` in the Automation job editor where jobs belong to one concrete computer. */
  allowAuto?: boolean;
  /** Resolved target when `Auto` is available; `null` when no computer is eligible for the project. */
  autoResolution?: AutoResolutionSummary | null;
  /** True while the daemon is resolving `POST /api/computers/placement` for Auto. */
  autoLoading?: boolean;
  /** Visual density matching the host surface. */
  variant?: "field" | "compact" | "inline";
  /** Static locked chip after a session is created — preserves exact height with zero layout jump. */
  locked?: boolean;
  disabled?: boolean;
  /** Hides the control completely when only This computer exists (`_uiux.md` U4). */
  hideWhenSingleComputer?: boolean;
  /** Opens the menu initially (for prototype states). */
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Emphasizes the inline Reconnect button on a specific offline computer (for review states). */
  highlightedReconnectId?: string;
  /** IDs of offline computers currently attempting an inline reconnect. */
  reconnectingIds?: readonly string[];
  onReconnect?: (computerId: string) => void;
  onUpgrade?: (computerId: string) => void;
  onAddComputer?: () => void;
  className?: string;
  triggerId?: string;
  testId?: string;
}

const TRIGGER_CLASS = {
  field: "",
  compact:
    "group/computer-picker h-7 w-auto max-w-full min-w-0 gap-1.5 rounded-md border-line bg-surface-2/70 px-2.5 py-0 text-eyebrow hover:bg-surface-2 [&>svg:last-child]:hidden",
  inline:
    "group/computer-picker inline-flex h-auto w-auto max-w-full min-w-0 gap-1 rounded-sm border-transparent bg-transparent px-1 py-0.5 text-form-hint shadow-none hover:bg-surface-2 [&>svg:last-child]:hidden",
};

function RemoteComputerOptions({
  computers,
  value,
  testId,
  separate,
  highlightedReconnectId,
  reconnectingIds,
  onReconnect,
  onUpgrade,
  onSelect,
}: Pick<
  RunOnPickerProps,
  "computers" | "value" | "highlightedReconnectId" | "reconnectingIds" | "onReconnect" | "onUpgrade"
> & {
  separate: boolean;
  testId: string;
  onSelect: (computer: RunOnTarget) => void;
}) {
  const locale = useLocale();

  if (!computers.length) return null;
  const reconnectingSet = new Set(reconnectingIds);
  return (
    <>
      {separate && <CommandSeparator />}
      <CommandSelectGroup heading={m.computers_computers({}, { locale })}>
        {computers.map(computer => (
          <RunOnComputerItem
            computer={computer}
            highlightReconnect={highlightedReconnectId === computer.id}
            key={computer.id}
            onReconnect={onReconnect}
            onSelect={onSelect}
            onUpgrade={onUpgrade}
            reconnecting={reconnectingSet.has(computer.id)}
            selected={value === computer.id}
            testIdPrefix={testId}
          />
        ))}
      </CommandSelectGroup>
    </>
  );
}

function triggerLabel(
  value: RunOnTarget,
  localComputer: LocalComputerFixture,
  computers: readonly ComputerFixture[],
  autoResolution: AutoResolutionSummary | null | undefined,
  autoLoading: boolean,
  locale: Locale
): RunOnTriggerSummary {
  if (value === "auto") {
    if (autoLoading) {
      return {
        kind: "auto",
        name: m.computers_auto({}, { locale }),
        suffix: m.computers_checking({}, { locale }),
        degraded: "connecting",
      };
    }
    if (autoResolution) {
      return {
        kind: "auto",
        name: m.computers_auto({}, { locale }),
        suffix: `→ ${autoResolution.computerName}`,
      };
    }
    return {
      kind: "auto",
      name: m.computers_auto({}, { locale }),
      suffix: m.computers_no_computer_ready({}, { locale }),
      degraded: "warning",
    };
  }
  if (value === "local") {
    return {
      kind: "local",
      name: localComputer.localRunAgents
        ? m.computers_this_computer({}, { locale })
        : m.computers_choose_computer({}, { locale }),
    };
  }
  const found = computers.find(item => item.id === value);
  if (!found) {
    return {
      kind: "local",
      name: localComputer.localRunAgents
        ? m.computers_this_computer({}, { locale })
        : m.computers_choose_computer({}, { locale }),
    };
  }
  if (found.status === "offline") {
    return {
      kind: "remote",
      name: found.name,
      suffix: m.computers_offline({}, { locale }),
      degraded: "offline",
      computer: found,
    };
  }
  if (found.status === "connecting") {
    return {
      kind: "remote",
      name: found.name,
      suffix: m.computers_connecting({}, { locale }),
      degraded: "connecting",
      computer: found,
    };
  }
  if (found.status === "needs_pro") {
    return {
      kind: "remote",
      name: found.name,
      suffix: m.computers_needs_pro({}, { locale }),
      degraded: "pro",
      computer: found,
    };
  }
  return { kind: "remote", name: found.name, computer: found };
}

/**
 * Pure, prop-driven `Run on` computer picker (`_uiux.md` U4).
 *
 * Placed immediately before the Project picker in Session Create, Kanban New Session,
 * and the Automation job editor (`allowAuto={false}`). Supports type-ahead filtering
 * while open, live `Auto → <computer>` preview, host load meters, inline `Reconnect`
 * on offline computers without closing the menu, and non-selectable `Needs Pro` rows.
 */
export function RunOnPicker({
  localComputer,
  computers,
  value,
  onChange,
  loadBalancingEnabled = false,
  allowAuto = true,
  autoResolution = null,
  autoLoading = false,
  variant = "field",
  locked = false,
  disabled = false,
  hideWhenSingleComputer = true,
  defaultOpen = false,
  onOpenChange,
  highlightedReconnectId,
  reconnectingIds,
  onReconnect,
  onUpgrade,
  onAddComputer,
  className,
  triggerId,
  testId = "run-on-picker",
}: RunOnPickerProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen);
  const [query, setQuery] = useState("");
  const listRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const frame = requestAnimationFrame(() => {
      const selectedItem = listRef.current?.querySelector<HTMLElement>('[data-checked="true"]');
      selectedItem?.scrollIntoView({ block: "nearest" });
    });
    return () => cancelAnimationFrame(frame);
  }, [open, value]);

  const enabledComputers = computers.filter(computer => computer.enabled);
  const showAuto = allowAuto && loadBalancingEnabled;

  if (hideWhenSingleComputer && enabledComputers.length === 0 && localComputer.localRunAgents) {
    return null;
  }

  const current = triggerLabel(
    value,
    localComputer,
    enabledComputers,
    autoResolution,
    autoLoading,
    locale
  );
  const showRunOnLabel = variant !== "field";

  if (locked) {
    return (
      <span
        className={cn(
          "inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-md border border-line bg-surface-2/60 text-small-body text-fg",
          variant === "compact" ? "h-7 px-2.5 text-eyebrow" : "h-input px-3",
          className
        )}
        data-locked="true"
        data-slot="run-on-picker"
        data-testid={testId}
      >
        <RunOnTriggerInner
          current={current}
          localComputer={localComputer}
          showRunOnLabel={showRunOnLabel}
        />
      </span>
    );
  }

  const changeOpen = (next: boolean) => {
    setOpen(next);
    if (!next) setQuery("");
    onOpenChange?.(next);
  };

  const handleSelect = (next: RunOnTarget) => {
    onChange(next);
    changeOpen(false);
  };

  return (
    <CommandSelect onOpenChange={changeOpen} open={open}>
      <CommandSelectTrigger
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-label={m.computers_run_on_name_value(
          { name: current.name, value: String(current.suffix ? ` ${current.suffix}` : "") },
          { locale }
        )}
        className={cn(TRIGGER_CLASS[variant], className)}
        data-slot="run-on-picker-trigger"
        data-testid={testId}
        disabled={disabled}
        variant={variant === "inline" ? "quiet" : "outline"}
        id={triggerId}
        onKeyDown={event => {
          if (open || !isTypeAheadKey(event)) return;
          setQuery(event.key);
          changeOpen(true);
        }}
        selected
      >
        <RunOnTriggerInner
          current={current}
          localComputer={localComputer}
          showRunOnLabel={showRunOnLabel}
        />
        {showRunOnLabel ? (
          <ChevronDown
            aria-hidden="true"
            className="size-3 shrink-0 text-subtle app-motion-safe:transition-transform duration-base ease-out group-aria-expanded/computer-picker:rotate-180"
          />
        ) : null}
      </CommandSelectTrigger>

      <CommandSelectShell
        align="start"
        className={cn(
          "flex max-h-[min(28rem,calc(var(--available-height,24rem)-0.5rem))] w-80 min-w-0 max-w-[calc(100vw-2rem)] flex-col overflow-hidden border border-line-strong bg-popover p-0 shadow-overlay",
          defaultOpen && "opacity-100! animate-none! transition-none!"
        )}
        commandProps={{
          label: m.computers_search_computers({}, { locale }),
          className: "flex max-h-full min-h-0 flex-1 flex-col overflow-hidden bg-popover",
        }}
        inputPlaceholder={m.computers_search_computers_9({}, { locale })}
        inputProps={{
          value: query,
          onValueChange: setQuery,
          "data-testid": `${testId}-search`,
        }}
        side="bottom"
      >
        <CommandList
          onKeyDown={handlePickerButtonKeyDown}
          className="min-h-0 max-h-[min(22.5rem,calc(var(--available-height,24rem)-5.5rem))] flex-1 overflow-y-auto"
          ref={listRef}
        >
          <CommandEmpty>{m.computers_no_matching_computer({}, { locale })}</CommandEmpty>

          <RunOnDefaultGroup
            autoLoading={autoLoading}
            autoResolution={autoResolution}
            localComputer={localComputer}
            onSelect={handleSelect}
            showAuto={showAuto}
            testId={testId}
            value={value}
          />

          <RemoteComputerOptions
            computers={enabledComputers}
            highlightedReconnectId={highlightedReconnectId}
            onReconnect={onReconnect}
            onSelect={handleSelect}
            onUpgrade={onUpgrade}
            reconnectingIds={reconnectingIds}
            separate={showAuto || localComputer.localRunAgents}
            testId={testId}
            value={value}
          />
        </CommandList>

        {onAddComputer ? (
          <div className="shrink-0 border-t border-line-soft bg-popover p-1">
            <Button
              className="h-8 w-full justify-start gap-2 px-2.5 text-small-body font-normal text-muted-foreground hover:text-fg"
              data-testid={`${testId}-add-computer`}
              onKeyDown={handlePickerButtonKeyDown}
              onClick={() => {
                changeOpen(false);
                onAddComputer();
              }}
              size="sm"
              type="button"
              variant="quiet"
            >
              <Plus aria-hidden="true" className="size-3.5 shrink-0" />
              <span>{m.computers_add_computer_9({}, { locale })}</span>
            </Button>
          </div>
        ) : null}
      </CommandSelectShell>
    </CommandSelect>
  );
}
