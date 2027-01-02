import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Switch } from "@compozy/ui";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsAdvancedFold } from "@/systems/settings/components/settings-advanced-fold";

import {
  loadBalancingWeightOptions,
  type ComputerFixture,
  type LoadBalancingWeight,
  type LocalComputerFixture,
} from "../lib/remote-computers-types";
import type { HostLimitsResponse, HostResourcesResponse } from "../types";
import { LoadBalancingRow } from "./load-balancing-row";

export interface LoadBalancingSectionProps {
  local: LocalComputerFixture;
  computers: readonly ComputerFixture[];
  /** The last answer of each computer that answers now. */
  hostResources: ReadonlyMap<ComputerId, HostResourcesResponse>;
  automaticLimits: ReadonlyMap<ComputerId, HostLimitsResponse>;
  enabled: boolean;
  /** Subagents with their own worktree can use the computers below. Applies only while `enabled`. */
  distributeSubagents: boolean;
  defaultOpen?: boolean;
  isPending?: boolean;
  onToggleEnabled: (next: boolean) => void;
  onToggleDistributeSubagents: (next: boolean) => void;
  onChangeLocalWeight: (weight: LoadBalancingWeight) => void;
  onChangeComputerWeight: (computerId: string, weight: LoadBalancingWeight) => void;
  /** Receives 0 for the calculated limit. */
  onChangeAutomaticLimit: (computerId: ComputerId, limit: number) => void;
}

function foldedSummaryText(
  enabled: boolean,
  local: LocalComputerFixture,
  computers: readonly ComputerFixture[],
  options: ReturnType<typeof loadBalancingWeightOptions>,
  locale: Locale
): string {
  if (!enabled) return m.computers_off({}, { locale });
  const overrides: string[] = [];
  const labelFor = (weight: LoadBalancingWeight) =>
    options.find(option => option.value === weight)?.shortLabel ??
    m.computers_priority_short_normal({}, { locale });

  if (local.localRunAgents && local.loadBalancingWeight !== 50) {
    overrides.push(`${local.name} ${labelFor(local.loadBalancingWeight)}`);
  }
  for (const computer of computers) {
    if (computer.loadBalancingWeight !== 50) {
      overrides.push(`${computer.name} ${labelFor(computer.loadBalancingWeight)}`);
    }
  }
  return overrides.length > 0
    ? overrides.slice(0, 3).join(" · ")
    : m.computers_on_balanced({}, { locale });
}

/**
 * Block 4 of Settings → Computers (`_uiux.md` U1, US-015):
 * Folded optional section shown only with at least 2 connected computers (including this computer
 * when local execution is on), carrying a live summary when collapsed. Each linked computer has a
 * row with its agents, load, preference and automatic limit, also while it is offline.
 */
export function LoadBalancingSection({
  local,
  computers,
  hostResources,
  automaticLimits,
  enabled,
  distributeSubagents,
  defaultOpen = false,
  isPending = false,
  onToggleEnabled,
  onToggleDistributeSubagents,
  onChangeLocalWeight,
  onChangeComputerWeight,
  onChangeAutomaticLimit,
}: LoadBalancingSectionProps) {
  const locale = useLocale();

  const linked = computers.filter(
    computer =>
      computer.enabled && computer.status !== "needs_pro" && computer.status !== "disabled"
  );
  const connectedRemotes = linked.filter(
    computer => computer.status === "connected" || computer.status === "needs_attention"
  );
  const connectedTotal = connectedRemotes.length + (local.localRunAgents ? 1 : 0);

  if (connectedTotal < 2 && !enabled) return null;

  const options = loadBalancingWeightOptions(locale);
  const summary = foldedSummaryText(enabled, local, linked, options, locale);
  const rows = local.localRunAgents ? [local, ...linked] : linked;

  return (
    <SettingsAdvancedFold
      data-testid="computers-load-balancing"
      defaultOpen={defaultOpen}
      label={
        <span className="flex flex-1 items-center justify-between gap-3">
          <span className="font-medium text-fg">{m.computers_load_balancing({}, { locale })}</span>
          <span
            className="text-meta font-normal text-muted-foreground"
            data-testid="computers-load-balancing-summary"
          >
            {summary}
          </span>
        </span>
      }
    >
      <div className="bg-card">
        <SettingRow
          control={
            <Switch
              aria-label={m.computers_enable_load_balancing({}, { locale })}
              checked={enabled}
              disabled={isPending}
              onCheckedChange={checked => onToggleEnabled(checked)}
            />
          }
          description={m.computers_adds_auto_to_run_on_so_new_sessions({}, { locale })}
          label={m.computers_enable_load_balancing({}, { locale })}
        />

        {enabled ? (
          <SettingRow
            control={
              <Switch
                aria-label={m.computers_use_other_computers_for_subagents({}, { locale })}
                checked={distributeSubagents}
                disabled={isPending}
                onCheckedChange={checked => onToggleDistributeSubagents(checked)}
              />
            }
            description={m.computers_subagents_with_their_own_worktree_can_run_below(
              {},
              { locale }
            )}
            label={m.computers_use_other_computers_for_subagents({}, { locale })}
          />
        ) : null}

        {rows.map(computer => (
          <LoadBalancingRow
            computer={computer}
            disabled={!enabled || isPending}
            key={computer.id}
            limits={enabled ? automaticLimits.get(computer.id) : undefined}
            onChangeLimit={limit => onChangeAutomaticLimit(computer.id, limit)}
            onChangeWeight={weight =>
              computer.id === LOCAL_COMPUTER_ID
                ? onChangeLocalWeight(weight)
                : onChangeComputerWeight(computer.id, weight)
            }
            sample={hostResources.get(computer.id)}
          />
        ))}
      </div>
    </SettingsAdvancedFold>
  );
}
