import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { StateGlyph, type StateGlyphState } from "@compozy/ui";

import type { SessionListTotals as Totals } from "../../hooks/use-session-list-view";

function sessionTotals(
  locale: Locale,
  totals: Totals
): readonly {
  key: keyof Totals;
  label: string;
  glyph: StateGlyphState;
}[] {
  const rules = new Intl.PluralRules(locale);
  return [
    {
      key: "needsYou",
      label:
        rules.select(totals.needsYou) === "one"
          ? m.session_sidebar_needs_you_one({}, { locale })
          : m.session_sidebar_needs_you_other({}, { locale }),
      glyph: "attention",
    },
    {
      key: "working",
      label: m.session_sidebar_working({}, { locale }),
      glyph: "running",
    },
    {
      key: "idle",
      label:
        rules.select(totals.idle) === "one"
          ? m.session_sidebar_idle_one({}, { locale })
          : m.session_sidebar_idle_other({}, { locale }),
      glyph: "idle",
    },
  ];
}

/**
 * The quiet footer under a session list: how many sessions in the list's whole
 * scope need you, are working, or sit idle — exact facet counts across answered
 * computers, never a loaded page. Names computers that could not answer (`R9`).
 */
export function SessionListTotals({
  totals,
  uncountedNames,
  testIdPrefix,
}: {
  totals: Totals | undefined;
  /** Names of computers omitted from the aggregate total (`R9`). */
  uncountedNames?: readonly string[];
  testIdPrefix: string;
}) {
  const locale = useLocale();

  const shown = totals ? sessionTotals(locale, totals).filter(item => totals[item.key] > 0) : [];
  const hasUncounted = (uncountedNames?.length ?? 0) > 0;
  if (shown.length === 0 && !hasUncounted) return null;
  return (
    <div className="shrink-0 border-t border-line">
      {totals && shown.length > 0 ? (
        <footer
          aria-label={m.session_sidebar_session_totals({}, { locale })}
          data-testid={`${testIdPrefix}-totals`}
          className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2 text-micro text-subtle"
        >
          {shown.map(item => (
            <span
              key={item.key}
              className="flex items-center gap-1.5"
              data-testid={`${testIdPrefix}-totals-${item.key}`}
            >
              <StateGlyph size="sm" state={item.glyph} still />
              <span>
                <span className="font-mono text-muted-foreground tabular-nums">
                  {totals[item.key].toLocaleString(locale)}
                </span>{" "}
                {item.label}
              </span>
            </span>
          ))}
        </footer>
      ) : null}
      {hasUncounted ? (
        <p
          className="m-0 px-4 pb-2 text-micro text-faint first:pt-2"
          data-testid={`${testIdPrefix}-not-counted`}
        >
          {m.session_sidebar_not_counted({}, { locale })} {uncountedNames!.join(", ")}
        </p>
      ) : null}
    </div>
  );
}
