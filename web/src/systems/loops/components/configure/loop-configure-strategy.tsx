import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Pill, RadioCard } from "@compozy/ui";

import type { LoopReattemptStrategy } from "../../lib/loop-config-draft";

interface LoopConfigureStrategyProps {
  /** `null` while the stored choice is still being read: the cards show, none is selected. */
  value: LoopReattemptStrategy | null;
  disabled?: boolean;
  onChange: (strategy: LoopReattemptStrategy) => void;
}

interface StrategyCard {
  value: LoopReattemptStrategy;
  label: string;
  testIdSuffix: string;
  isDefault: boolean;
  description: string;
}

const strategyCardsForLocale = (locale = getLocale()): StrategyCard[] => [
  {
    value: "failed_only",
    label: m.loops_retry_what_failed({}, { locale }),
    testIdSuffix: "failed-only",
    isDefault: true,
    description: m.loops_re_runs_only_the_steps_that_failed_review({}, { locale }),
  },
  {
    value: "full_body",
    label: m.loops_start_over_each_round({}, { locale }),
    testIdSuffix: "full-body",
    isDefault: false,
    description: m.loops_re_runs_every_step_each_round_safer_but({}, { locale }),
  },
  {
    value: "halt",
    label: m.loops_stop_and_wait_for_me({}, { locale }),
    testIdSuffix: "halt",
    isDefault: false,
    description: m.loops_stops_after_a_failed_round_until_you_start({}, { locale }),
  },
];

export function LoopConfigureStrategy({ value, disabled, onChange }: LoopConfigureStrategyProps) {
  const locale = useLocale();

  return (
    <div
      className="grid grid-cols-1 gap-2.5 @lg/configure:grid-cols-3"
      data-testid="loop-configure-strategy"
      role="radiogroup"
      aria-label={m.loops_if_a_round_fails({}, { locale })}
    >
      {strategyCardsForLocale(locale).map(card => (
        <RadioCard
          key={card.value}
          data-testid={`loop-configure-strategy-${card.testIdSuffix}`}
          aria-label={card.label}
          selected={value === card.value}
          disabled={disabled}
          onSelect={() => onChange(card.value)}
          title={
            <span className="flex items-center gap-2">
              <span>{card.label}</span>
              {card.isDefault ? (
                <Pill size="xs" tone="neutral">
                  {m.loops_default_3({}, { locale })}
                </Pill>
              ) : null}
            </span>
          }
          titleClassName="whitespace-normal"
          description={card.description}
        />
      ))}
    </div>
  );
}
