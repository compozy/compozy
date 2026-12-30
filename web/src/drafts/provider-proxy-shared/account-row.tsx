/**
 * One account (S3): mark, name, plan and state on the left; what is left, when it resets and the
 * bar on the right. Opening it shows every limit, the facts and the actions in place.
 */
import { ChevronRight, Pin, TriangleAlert } from "@compozy/ui/icons";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  KindIcon,
  cn,
} from "@compozy/ui";

import { AccountDetail } from "./account-detail";
import { formatWait } from "./format";
import type { TestState } from "./hooks/use-usage-accounts";
import {
  limitTone,
  providerName,
  rowLimit,
  tightestLimit,
  type AccountLimit,
  type UsageAccount,
  type UsagePeriod,
} from "./model";
import { QuotaBar } from "./quota-bar";
import { limitInk, limitText } from "./tone";

export interface AccountRowProps {
  account: UsageAccount;
  label: string;
  period: UsagePeriod;
  open: boolean;
  pinned: boolean;
  /** No proxy: the row names the limit of the menu bar when that one is worse. */
  alone: boolean;
  /** The proxy does not answer: numbers dim and the actions go. */
  offline: boolean;
  test: TestState | null;
  onToggle: () => void;
  onTogglePin: () => void;
  onRefresh: () => void;
  onTest: () => void;
}

const PERIOD_WORD: Record<UsagePeriod, string> = { week: "weekly", session: "5-hour" };

function stateWords(account: UsageAccount): { text: string; warn: boolean } | null {
  switch (account.state) {
    case "waiting":
      return {
        text: account.returnsAt ? `Back in ${formatWait(account.returnsAt)}` : "No return time",
        warn: false,
      };
    case "signin":
      return { text: "Sign in again in the proxy", warn: true };
    case "off":
      return { text: "Off in the proxy", warn: false };
    case "failed":
      return { text: "Last reading failed", warn: true };
    default:
      return null;
  }
}

function RowMeter({
  account,
  limit,
  period,
  stale,
}: {
  account: UsageAccount;
  limit: AccountLimit | null;
  period: UsagePeriod;
  stale: boolean;
}) {
  // The state words already say why this account has no numbers.
  if (account.balance && (!limit || limit.remaining === null)) {
    return (
      <span className="shrink-0 text-end text-meta font-medium text-fg tabular-nums">
        {account.balance}
      </span>
    );
  }
  if (!limit && account.limits.length === 0) return null;
  if (!limit) {
    return (
      <span className="w-34 shrink-0 text-end @max-[26rem]/usage:w-24 text-meta text-muted-foreground">
        No {PERIOD_WORD[period]} window
      </span>
    );
  }
  return (
    <span className="flex w-34 shrink-0 flex-col gap-1.5 @max-[26rem]/usage:w-24">
      <span className="flex items-baseline justify-between gap-2 text-meta tabular-nums">
        <span className={cn("font-medium", limitInk(limit.remaining, stale))}>
          {limitText(limit)}
        </span>
        <span className="text-muted-foreground">
          {limit.resetsAt === null ? "No reset time" : formatWait(limit.resetsAt)}
        </span>
      </span>
      <QuotaBar label={limit.label} remaining={limit.remaining} stale={stale} />
    </span>
  );
}

function accessibleName(
  account: UsageAccount,
  label: string,
  limit: AccountLimit | null,
  state: string | undefined
) {
  return [
    label,
    // A direct row already has the provider's name as its label.
    label.startsWith(providerName(account.provider)) ? null : providerName(account.provider),
    account.alias,
    account.plan,
    limit && limit.remaining !== null
      ? `${limit.label} ${limit.remaining}% left`
      : (account.balance ?? "No reading"),
    limit?.resetsAt ? `resets in ${formatWait(limit.resetsAt)}` : null,
    state,
  ]
    .filter(Boolean)
    .join(", ");
}

/** "Fable 5 at 12%", when the menu bar shows a worse limit than the one of this row. */
function tighterWords(account: UsageAccount, limit: AccountLimit | null): string | null {
  const tightest = tightestLimit(account);
  if (!tightest || !limit || limit.remaining === null || tightest.id === limit.id) return null;
  if (limitTone(tightest.remaining) === limitTone(limit.remaining)) return null;
  return `${tightest.label} at ${tightest.remaining}%`;
}

/** A direct provider that cannot be read: the reason, and its one step when there is one. */
export function BlockedRow({
  account,
  label,
  disabled,
  onAction,
}: {
  account: UsageAccount;
  label: string;
  disabled: boolean;
  onAction: () => void;
}) {
  const { notice } = account;
  if (!notice) return null;
  return (
    <div className="flex min-w-0 items-center gap-3 px-4 py-3" data-account={account.id}>
      <KindIcon aria-hidden="true" className="size-5.5" kind={account.provider} tone="default" />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-body font-medium text-fg">{label}</span>
        <span className="flex min-w-0 items-start gap-1 text-meta text-pretty text-muted-foreground">
          {notice.warn ? (
            <TriangleAlert aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-warning" />
          ) : null}
          <span className={cn("min-w-0", notice.warn && "text-fg-2")}>{notice.text}</span>
        </span>
      </span>
      {notice.action && !disabled ? (
        <Button
          aria-label={`${notice.action}, ${label}`}
          className="border-line-strong"
          onClick={onAction}
          size="sm"
          variant="outline"
        >
          {notice.action}
        </Button>
      ) : null}
    </div>
  );
}

export function AccountRow({
  account,
  label,
  period,
  open,
  pinned,
  alone,
  offline,
  test,
  onToggle,
  onTogglePin,
  onRefresh,
  onTest,
}: AccountRowProps) {
  const limit = rowLimit(account, period);
  const state = stateWords(account);
  const otherPeriod = limit !== null && limit.remaining !== null && limit.period !== period;
  // A problem takes the line for itself.
  const caption = state?.warn
    ? ""
    : [
        alone ? tighterWords(account, limit) : null,
        account.alias,
        account.plan,
        otherPeriod ? limit.label : null,
      ]
        .filter(Boolean)
        .join(" · ");
  return (
    <Collapsible
      className="flex min-w-0 flex-col data-open:bg-surface-2"
      data-account={account.id}
      onOpenChange={onToggle}
      open={open}
    >
      <CollapsibleTrigger
        aria-label={accessibleName(account, label, limit, state?.text)}
        className={cn(
          "group/account flex w-full min-w-0 items-center gap-3 px-4 py-3 text-start transition-colors duration-fast",
          "hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
        )}
      >
        <KindIcon
          aria-hidden="true"
          className={cn("size-5.5", account.state === "off" && "opacity-50")}
          kind={account.provider}
          tone="default"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex min-w-0 items-center gap-1.5">
            <span
              className={cn(
                "truncate text-body font-medium",
                account.state === "off" ? "text-muted-foreground" : "text-fg"
              )}
            >
              {label}
            </span>
            {pinned ? (
              <Icon aria-label="Pinned" as={Pin} className="size-3 text-muted-foreground" />
            ) : null}
          </span>
          <span className="flex min-w-0 items-center gap-1 text-meta text-muted-foreground">
            {state?.warn ? (
              <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
            ) : null}
            <span className="truncate">
              {state ? <span className="text-fg-2">{state.text}</span> : null}
              {state && caption ? " · " : null}
              {caption}
            </span>
          </span>
        </span>
        <RowMeter
          account={account}
          limit={limit}
          period={period}
          stale={offline || account.state === "failed"}
        />
        <ChevronRight
          aria-hidden="true"
          className="size-3.5 shrink-0 text-subtle duration-base ease-out group-data-panel-open/account:rotate-90 app-motion-safe:transition-transform"
        />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <AccountDetail
          account={account}
          offline={offline}
          onRefresh={onRefresh}
          onTest={onTest}
          onTogglePin={onTogglePin}
          pinned={pinned}
          test={test}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}
