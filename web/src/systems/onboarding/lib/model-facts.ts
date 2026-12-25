import * as m from "@compozy/i18n/messages/onboarding";
import { getLocale, type Locale } from "@compozy/i18n";
import type { RuntimeModelOption } from "@/systems/runtime";

/**
 * One fact about the selected model. `value` is the emphasised token (a price);
 * `label` is the words that give it meaning.
 */
export interface OnboardingModelFact {
  id: string;
  value: string | null;
  label: string;
}

/**
 * Two decimals read cleanly for the common rates, but a configured sub-cent rate
 * must never round to `0` — that would state a price the provider does not charge.
 */
function formatRate(rate: number, locale: Locale): string {
  const rounded = Number(rate.toFixed(2));
  if (rounded > 0 || rate === 0) return rounded.toLocaleString(locale);
  return `<${(0.01).toLocaleString(locale)}`;
}

/**
 * First-run facts for the selected model. Only the price earns a line here —
 * context size, tool support, and reasoning levels live in the model picker.
 * An unknown price is omitted rather than rendered as zero.
 */
export function onboardingModelFacts(
  model: RuntimeModelOption | undefined,
  locale: Locale = getLocale()
): OnboardingModelFact[] {
  const input = model?.cost_input ?? null;
  const output = model?.cost_output ?? null;
  if (input === null || output === null) return [];
  return [
    {
      id: "price",
      value: m.onboarding_in_out(
        { rate: formatRate(input, locale), rate2: formatRate(output, locale) },
        { locale }
      ),
      label: m.onboarding_per_million_tokens({}, { locale }),
    },
  ];
}
