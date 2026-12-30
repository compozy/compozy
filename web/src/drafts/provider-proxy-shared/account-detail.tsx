import { Pin, PinOff, RefreshCw } from "@compozy/ui/icons";

import { Button, Icon, Spinner, cn } from "@compozy/ui";

import { formatClock, formatMoment } from "./format";
import type { TestState } from "./hooks/use-usage-accounts";
import { tightestLimit, type AccountLimit, type UsageAccount } from "./model";
import { QuotaBar } from "./quota-bar";
import { limitInk, limitText } from "./tone";

const PERIOD_SUFFIX = { week: "weekly", session: "5 hours", month: "monthly" } as const;

/** "Gemini · weekly" when the name alone does not say the period. */
function limitName(limit: AccountLimit, limits: readonly AccountLimit[]): string {
  const repeated = limits.filter(other => other.label === limit.label).length > 1;
  return repeated ? `${limit.label} · ${PERIOD_SUFFIX[limit.period]}` : limit.label;
}

function LimitLine({ limit, name, stale }: { limit: AccountLimit; name: string; stale: boolean }) {
  return (
    <li className="flex flex-col gap-1.5">
      <span className="flex items-baseline gap-2 text-small-body">
        <span className="font-medium text-fg">{name}</span>
        <span className={cn("tabular-nums", limitInk(limit.remaining, stale))}>
          {limitText(limit)}
        </span>
        <span className="ms-auto text-meta text-muted-foreground tabular-nums">
          {limit.resetsAt === null
            ? (limit.resetText ?? "No reset time")
            : formatMoment(limit.resetsAt)}
        </span>
      </span>
      <QuotaBar label={name} remaining={limit.remaining} stale={stale} />
    </li>
  );
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-3 text-meta">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-fg tabular-nums">{value}</dd>
    </div>
  );
}

const NO_READING: Partial<Record<UsageAccount["state"], string>> = {
  signin: "The proxy lost the sign-in of this account. Sign in again there to use it.",
  off: "This account is turned off in the proxy. Sessions do not use it.",
};

export interface AccountDetailProps {
  account: UsageAccount;
  pinned: boolean;
  offline: boolean;
  test: TestState | null;
  onTogglePin: () => void;
  onRefresh: () => void;
  onTest: () => void;
}

export function AccountDetail({
  account,
  pinned,
  offline,
  test,
  onTogglePin,
  onRefresh,
  onTest,
}: AccountDetailProps) {
  const stale = offline || account.state === "failed";
  const message = account.error ?? NO_READING[account.state];
  const waiting = account.state === "waiting";
  return (
    <div className="flex flex-col gap-4 px-4 pt-1 pb-4">
      {message ? <p className="text-small-body text-pretty text-fg-2">{message}</p> : null}
      {account.limits.length > 0 ? (
        <ul aria-label="Limits" className="flex flex-col gap-3">
          {account.limits.map(limit => (
            <LimitLine
              key={limit.id}
              limit={limit}
              name={limitName(limit, account.limits)}
              stale={stale}
            />
          ))}
        </ul>
      ) : null}
      <dl className="flex flex-col gap-1.5">
        {account.facts?.map(fact => (
          <Fact key={fact.label} label={fact.label} value={fact.value} />
        ))}
        {account.extraUsage ? <Fact label="Extra usage" value={account.extraUsage} /> : null}
        {account.manualResets === undefined ? null : (
          <Fact label="Manual resets" value={String(account.manualResets)} />
        )}
        <Fact
          label="Last reading"
          value={account.readAt === null ? "Never" : formatClock(account.readAt)}
        />
      </dl>
      {test === "failed" ? (
        <p className="text-meta text-fg-2" role="status">
          Still at the limit. Tested at 11:21.
        </p>
      ) : null}
      {offline ? null : (
        <div className="flex flex-wrap items-center gap-2">
          {tightestLimit(account) ? (
            <Button
              className="border-line-strong"
              onClick={onTogglePin}
              size="sm"
              variant="outline"
            >
              <Icon as={pinned ? PinOff : Pin} />
              {pinned ? "Unpin" : "Pin to menu bar"}
            </Button>
          ) : null}
          <span className="flex-1" />
          {waiting ? (
            <Button
              aria-busy={test === "running" || undefined}
              className="border-line-strong"
              disabled={test === "running"}
              onClick={onTest}
              size="sm"
              variant="outline"
            >
              {test === "running" ? <Spinner aria-hidden="true" className="size-3" /> : null}
              {test === "running" ? "Testing…" : "Test now"}
            </Button>
          ) : null}
          <Button className="border-line-strong" onClick={onRefresh} size="sm" variant="outline">
            <Icon as={RefreshCw} />
            Refresh
          </Button>
        </div>
      )}
    </div>
  );
}
