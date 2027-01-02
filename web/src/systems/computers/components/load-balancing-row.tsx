import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { SettingRow } from "@/systems/settings/components/setting-row";

import { agentSlotsText, toComputerCapacityView } from "../lib/agent-capacity";
import {
  loadBalancingWeightOptions,
  type ComputerFixture,
  type LoadBalancingWeight,
  type LocalComputerFixture,
} from "../lib/remote-computers-types";
import type { HostLimitsResponse, HostResourcesResponse } from "../types";
import { AutomaticLimitField } from "./automatic-limit-field";
import { ComputerLoadMeter } from "./computer-load-meter";
import { ComputerPlatformIcon } from "./computer-platform-icon";

/** Where the computer is, or why it does not answer. */
function connectionText(computer: ComputerFixture | LocalComputerFixture, locale: Locale): string {
  if (!("status" in computer)) return m.computers_this_computer({}, { locale });
  switch (computer.status) {
    case "offline":
      return computer.lastConnectedAt
        ? m.computers_offline_last_contact({ when: computer.lastConnectedLabel }, { locale })
        : m.computers_offline({}, { locale });
    case "connecting":
      return m.computers_connecting({}, { locale });
    case "incompatible":
      return m.computers_update_required({}, { locale });
    default:
      return computer.routeInUse?.label ?? m.computers_connected({}, { locale });
  }
}

export interface LoadBalancingRowProps {
  computer: ComputerFixture | LocalComputerFixture;
  sample: HostResourcesResponse | undefined;
  /** Absent while the limit is not known, or while Load balancing is off. */
  limits: HostLimitsResponse | undefined;
  disabled: boolean;
  onChangeWeight: (weight: LoadBalancingWeight) => void;
  onChangeLimit: (limit: number) => void;
}

/** One computer of Load balancing: agents and limit, load, preference and automatic limit. */
export function LoadBalancingRow({
  computer,
  sample,
  limits,
  disabled,
  onChangeWeight,
  onChangeLimit,
}: LoadBalancingRowProps) {
  const locale = useLocale();

  const answers =
    !("status" in computer) ||
    computer.status === "connected" ||
    computer.status === "needs_attention";
  const capacity = toComputerCapacityView(answers ? sample : null);
  const details = [
    connectionText(computer, locale),
    capacity.updateRequired ? m.computers_update_required({}, { locale }) : null,
    capacity.onBattery ? m.computers_on_battery({}, { locale }) : null,
    capacity.lowDisk ? m.computers_low_disk_space({}, { locale }) : null,
  ].filter(detail => detail !== null);

  return (
    <SettingRow
      control={
        <div className="flex flex-col items-end gap-2">
          <div className="flex flex-wrap items-center justify-end gap-3">
            {answers ? (
              <>
                <span
                  aria-label={
                    capacity.agents
                      ? undefined
                      : m.computers_agents_unknown({ name: computer.name }, { locale })
                  }
                  className="text-eyebrow text-fg tabular-nums"
                  data-testid={`load-balancing-agents-${computer.id}`}
                  role={capacity.agents ? undefined : "img"}
                >
                  {agentSlotsText(capacity.agents, locale)}
                </span>
                <ComputerLoadMeter computerName={computer.name} load={computer.load} />
              </>
            ) : null}
            <NativeSelect
              aria-label={m.computers_load_balancing_preference_for_name(
                { name: computer.name },
                { locale }
              )}
              data-testid={`load-balancing-weight-${computer.id}`}
              disabled={disabled}
              onChange={event => onChangeWeight(Number(event.target.value) as LoadBalancingWeight)}
              size="sm"
              value={String(computer.loadBalancingWeight)}
            >
              {loadBalancingWeightOptions(locale).map(option => (
                <NativeSelectOption key={option.value} value={String(option.value)}>
                  {option.label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </div>
          {answers && limits ? (
            <AutomaticLimitField
              computerName={computer.name}
              editable={
                computer.id === LOCAL_COMPUTER_ID ||
                ("scopes" in computer && computer.scopes.includes("settings:write"))
              }
              limits={limits}
              onChange={onChangeLimit}
              testId={`load-balancing-limit-${computer.id}`}
            />
          ) : null}
        </div>
      }
      data-testid={`load-balancing-row-${computer.id}`}
      description={details.join(" · ")}
      label={
        <span className="inline-flex items-center gap-2">
          <ComputerPlatformIcon
            iconKind={computer.iconKind}
            platform={computer.platform}
            size="xs"
            tone="muted"
          />
          <span>{computer.name}</span>
        </span>
      }
    />
  );
}
