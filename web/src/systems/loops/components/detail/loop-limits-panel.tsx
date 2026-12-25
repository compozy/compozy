import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Gauge } from "@compozy/ui/icons";

import { PropertyRow } from "@compozy/ui";

import { buildLoopLimits } from "../../lib/loop-limits";
import { resolveLoopEffectiveConfig } from "../../lib/loop-effective-config";
import type { LoopEffectiveConfig } from "../../types";
import { LoopRailSection } from "../loop-rail-section";

interface LoopLimitsPanelProps {
  effectiveConfig: LoopEffectiveConfig;
}

export function LoopLimitsPanel({ effectiveConfig }: LoopLimitsPanelProps) {
  const locale = useLocale();

  const rows = buildLoopLimits(effectiveConfig, locale);
  const effective = resolveLoopEffectiveConfig(effectiveConfig);
  const rounds =
    effective.iteration_cap === 0
      ? m.loops_no_round_limit_2({}, { locale })
      : effective.iteration_cap === 1
        ? m.loops_1_round({}, { locale })
        : m.loops_iteration_cap_rounds({ iteration_cap: effective.iteration_cap }, { locale });
  const budgets =
    effective.budget_tokens > 0 || effective.budget_wall_sec > 0
      ? m.loops_budgets_set({}, { locale })
      : m.loops_no_budgets({}, { locale });
  return (
    <LoopRailSection
      data-testid="loop-limits"
      gist={`${rounds} · ${budgets}`}
      icon={<Gauge aria-hidden="true" className="size-3.5" />}
      title={m.loops_limits({}, { locale })}
    >
      <div className="flex flex-col px-4 py-1">
        {rows.map(row => (
          <PropertyRow
            data-testid="loop-limit-row"
            key={row.label}
            label={row.label}
            valueTitle={row.ceiling || row.value}
          >
            {row.value}
          </PropertyRow>
        ))}
      </div>
    </LoopRailSection>
  );
}
