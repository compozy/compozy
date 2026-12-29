/** How many sessions wait for the owner. Each press goes to the next one. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight, Hand } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

export interface AttentionPillProps {
  count: number;
  /** Position of the session on the screen, from 1. Null before the first press. */
  position: number | null;
  onNext: () => void;
}

function wordsOf(count: number, position: number | null, locale: Locale) {
  const format = new Intl.NumberFormat(locale);
  const total = format.format(count);
  if (count > 1 && position !== null) {
    const at = { position: format.format(position), count: total };
    return {
      shown: m.fleet_needs_you_position(at, { locale }),
      spoken: m.fleet_needs_you_at(at, { locale }),
    };
  }
  const one = new Intl.PluralRules(locale).select(count) === "one";
  const all = one
    ? m.fleet_needs_you_one({ count: total }, { locale })
    : m.fleet_needs_you_other({ count: total }, { locale });
  return { shown: all, spoken: all };
}

export function AttentionPill({ count, position, onNext }: AttentionPillProps) {
  const locale = useLocale();
  if (count === 0) return null;
  const { shown, spoken } = wordsOf(count, position, locale);
  return (
    <Button
      aria-label={m.fleet_needs_you_next({ label: spoken }, { locale })}
      className="fv-attn-button rounded-pill tabular-nums shadow-overlay hover:brightness-110"
      data-fv-chrome=""
      data-testid="fleet-attention-pill"
      onClick={onNext}
      size="sm"
      type="button"
    >
      <Hand aria-hidden="true" data-icon="inline-start" />
      {shown}
      <ChevronRight aria-hidden="true" data-icon="inline-end" />
    </Button>
  );
}
