import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  ActivityLog,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Eyebrow,
  localeFormatter,
  PillGroup,
  TopbarOverflowIcon,
} from "@compozy/ui";
import { useState, type ReactNode } from "react";
import type {
  ActivityDecision,
  CompanionActivity as Model,
  Delivery,
} from "../../../lib/companion-activity";

const clock = localeFormatter(Intl.DateTimeFormat, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
const states = {
  done: m.session_background_activity_done,
  waiting: m.session_background_activity_waiting,
  blocked: m.session_background_activity_blocked,
  needs_you: m.session_background_needs_you,
  unchecked: m.session_background_activity_unchecked,
};

/** The gap and the next step. A delivery without them keeps the ID of its request. */
function deliveryDetail(row: Delivery, locale: Locale) {
  const next = row.nextAction
    ? m.session_background_delivery_next({ action: row.nextAction }, { locale })
    : undefined;
  return [row.gap, next].filter(Boolean).join(" ") || row.request;
}

function DeliveryLog({ activity }: { activity: Model }) {
  const locale = useLocale();
  if (!activity.deliveries.length) return null;
  return (
    <ActivityLog
      className="px-4"
      entries={activity.deliveries.map((row, index) => ({
        id: row.id,
        action: states[row.state]({}, { locale }),
        quote:
          row.quote ??
          m.session_background_activity_request_number(
            { number: activity.deliveries.length - index },
            { locale }
          ),
        detail: deliveryDetail(row, locale),
        timeLabel: clock(locale).format(new Date(row.createdAt)),
      }))}
    />
  );
}

function ruleLabel(subject: string, enabled: boolean, locale: Locale) {
  if (enabled) return m.session_background_activity_remove({}, { locale });
  if (subject.startsWith("command:"))
    return m.session_background_activity_command({ command: subject.slice(8) }, { locale });
  return m.session_background_activity_tool({}, { locale });
}

function RuleMenu({ subject, activity }: { subject: string; activity: Model }) {
  const locale = useLocale();
  const enabled = activity.subjects.includes(subject);
  const label = ruleLabel(subject, enabled, locale);
  const disabled = activity.fullAccess || activity.saving || !activity.setRule;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        disabled={disabled}
        aria-label={m.session_background_activity_menu(
          { action: subject.replace(/^command:/, "") },
          { locale }
        )}
        title={activity.fullAccess ? m.session_background_activity_full({}, { locale }) : label}
        render={<Button size="icon-sm" type="button" variant="quiet" />}
      >
        <TopbarOverflowIcon aria-hidden="true" className="size-4" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem disabled={disabled} onClick={() => activity.setRule?.(subject, !enabled)}>
          {label}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function decisionReason(row: ActivityDecision, locale: Locale) {
  if (row.decided_by !== "policy") return row.reason;
  switch (row.reason) {
    case "full_access_suspicious":
      return m.session_background_activity_access_suspicious({}, { locale });
    case "full_access":
      return m.session_background_activity_access_allowed({}, { locale });
    case "permitted":
      return m.session_background_activity_permitted({}, { locale });
    case "remembered_allow":
      return m.session_background_activity_remembered({}, { locale });
    case "policy_approved":
      return m.session_background_activity_delegated({}, { locale });
    default:
      return row.reason;
  }
}

function DecisionRow({
  row,
  activity,
  readOnly,
}: {
  row: ActivityDecision;
  activity: Model;
  readOnly: boolean;
}) {
  const locale = useLocale();
  const source =
    row.decided_by === "reviewer"
      ? m.session_background_activity_reviewer({}, { locale })
      : m.session_background_activity_rule({}, { locale });
  return (
    <li className="flex min-w-0 items-start gap-2 py-2.5">
      <div className="flex min-w-0 flex-1 flex-col gap-1 wrap-anywhere">
        <div className="flex flex-wrap items-baseline justify-between gap-1 text-meta text-subtle">
          <span>{source}</span>
          <time dateTime={row.created_at} className="tabular-nums">
            {clock(locale).format(new Date(row.created_at))}
          </time>
        </div>
        <span className="text-small-body font-medium text-fg">
          {(row.summary || row.tool_id).replace(/^command:/, "")}
        </span>
        <span className="text-meta text-muted-foreground">{decisionReason(row, locale)}</span>
      </div>
      {!readOnly && row.subject && <RuleMenu subject={row.subject} activity={activity} />}
    </li>
  );
}

function DecisionNotices({ activity, readOnly }: { activity: Model; readOnly: boolean }) {
  const locale = useLocale();
  const failure = activity.failed || activity.rulesUnavailable;
  return (
    <div className="flex flex-col gap-1 text-meta text-muted-foreground" role="status">
      {activity.fullAccess && !readOnly && (
        <span>{m.session_background_activity_full({}, { locale })}</span>
      )}
      {activity.saveFailed && (
        <span>{m.session_background_activity_rule_failed({}, { locale })}</span>
      )}
      {activity.failed && <span>{m.session_background_activity_failed({}, { locale })}</span>}
      {activity.rulesUnavailable && (
        <span>{m.session_background_activity_rules_failed({}, { locale })}</span>
      )}
      {failure && (
        <Button size="xs" variant="secondary" type="button" onClick={activity.retry}>
          {m.session_background_try_again_2({}, { locale })}
        </Button>
      )}
    </div>
  );
}

function DecisionList({ activity, readOnly }: { activity: Model; readOnly: boolean }) {
  const locale = useLocale();
  return (
    <div className="px-4 pb-4">
      <DecisionNotices activity={activity} readOnly={readOnly} />
      {activity.decisions.length === 0 && !activity.failed && (
        <p className="text-small-body text-muted-foreground">
          {activity.loading
            ? m.session_background_activity_loading({}, { locale })
            : m.session_background_activity_empty({}, { locale })}
        </p>
      )}
      <ul className="divide-y divide-line-soft">
        {activity.decisions.map(row => (
          <DecisionRow row={row} key={row.id} activity={activity} readOnly={readOnly} />
        ))}
      </ul>
      {activity.loadMore && (
        <Button
          size="xs"
          type="button"
          variant="secondary"
          disabled={activity.loadingMore}
          onClick={activity.loadMore}
        >
          {activity.loadingMore
            ? m.session_background_loading_more({}, { locale })
            : m.session_background_activity_more({}, { locale })}
        </Button>
      )}
    </div>
  );
}

export function CompanionActivity({
  activity,
  readOnly,
  children,
}: {
  activity: Model;
  readOnly: boolean;
  children: ReactNode;
}) {
  const locale = useLocale();
  const [filter, setFilter] = useState<"recent" | "decisions">("recent");
  const title = m.session_background_activity_title({}, { locale });
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-3 pt-4">
      <div className="flex flex-col gap-2 px-4">
        <div className="flex items-center justify-between gap-2">
          <Eyebrow className="text-fg">{title}</Eyebrow>
          <span role="status" className="text-meta text-muted-foreground">
            {activity.reviewing && m.session_background_activity_reviewing({}, { locale })}
          </span>
        </div>
        <PillGroup<"recent" | "decisions">
          aria-label={title}
          className="flex-wrap"
          value={filter}
          onChange={next => {
            setFilter(next);
            activity.onDecisionFilter?.(next === "decisions");
          }}
          items={[
            { value: "recent", label: m.session_background_activity_recent({}, { locale }) },
            { value: "decisions", label: m.session_background_activity_without({}, { locale }) },
          ]}
        />
      </div>
      {filter === "decisions" ? (
        <DecisionList activity={activity} readOnly={readOnly} />
      ) : (
        <>
          <DeliveryLog activity={activity} />
          {children}
        </>
      )}
    </section>
  );
}
