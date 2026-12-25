import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  PAGE_CONTENT_GUTTER,
  useRelativeTick,
} from "@compozy/ui";

import { formatRelativeTime } from "@/systems/automation";

/**
 * `7 automations · 6 on · next run in 14h`. While more pages exist the loaded
 * rows can't speak for the whole list: `60 automations · 50 shown`.
 */
export function AutomationListFooter({
  total,
  enabledCount,
  loadedCount,
  nextRunAt,
}: {
  /** Both kinds' totals; null while one is unknown or failed. */
  total: number | null;
  /** Null until every page is loaded. */
  enabledCount: number | null;
  loadedCount: number;
  nextRunAt: string | null;
}) {
  const locale = useLocale();
  const now = useRelativeTick(nextRunAt ?? "");
  const next = nextRunAt
    ? formatRelativeTime(nextRunAt, now, locale).replace(/^(?:In|Em|Daqui a) /i, "")
    : null;
  return (
    <p
      className="px-1 pt-3 text-form-hint text-subtle tabular-nums"
      data-testid="automations-list-footer"
    >
      {total === 1
        ? m.shell_apps_1_automation({}, { locale })
        : m.shell_apps_automations(
            { value: total?.toLocaleString(locale) ?? "—" },
            { locale }
          )}{" "}
      ·{" "}
      {enabledCount === null
        ? m.shell_apps_shown({ loadedCount: loadedCount.toLocaleString(locale) }, { locale })
        : m.shell_apps_on({ enabledCount: enabledCount.toLocaleString(locale) }, { locale })}
      {next ? m.shell_apps_next_run_in({ next }, { locale }) : null}
    </p>
  );
}

/**
 * A load failed while rows are on screen: one list failed (Business Rule 17),
 * or a refresh of every shown list failed and the cached rows stay.
 */
export function AutomationPartialAlert({
  failed,
  onRetry,
}: {
  failed: "schedule" | "event" | "refresh";
  onRetry: () => void;
}) {
  const locale = useLocale();
  const title =
    failed === "refresh"
      ? m.shell_apps_couldnt_refresh_automations({}, { locale })
      : failed === "schedule"
        ? m.shell_apps_couldnt_load_scheduled_automations({}, { locale })
        : m.shell_apps_couldnt_load_event_automations({}, { locale });
  return (
    <div className="border-b border-line py-3">
      <div className={PAGE_CONTENT_GUTTER}>
        <Alert data-testid="automations-partial-alert" variant="warning">
          <AlertCircle aria-hidden="true" className="size-4" />
          <AlertTitle>{title}</AlertTitle>
          <AlertDescription>
            <Button onClick={onRetry} size="sm" type="button" variant="secondary">
              {m.shell_apps_try_again({}, { locale })}
            </Button>
          </AlertDescription>
        </Alert>
      </div>
    </div>
  );
}
