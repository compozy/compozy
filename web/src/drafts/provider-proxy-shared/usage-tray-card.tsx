/**
 * What the menu bar item says on hover: the pinned account, then every provider with one mark for
 * each account. A filled mark is an account that can work now. Without a proxy, each provider has
 * the limit that ends first.
 */
import { Unplug } from "@compozy/ui/icons";

import { Icon, KindIcon, cn } from "@compozy/ui";

import { formatClock, formatWait } from "./format";
import type { UsageAccountsModel } from "./hooks/use-usage-accounts";
import {
  providerName,
  rowLimit,
  signInName,
  tightestLimit,
  type AccountPool,
  type UsageAccount,
} from "./model";
import { QuotaBar } from "./quota-bar";
import { limitInk, limitText } from "./tone";

/** More accounts than this and the marks are too thin to count. */
const MAX_MARKS = 12;

function AccountMarks({ pool, stale }: { pool: AccountPool; stale: boolean }) {
  const total = pool.accounts.length;
  if (total > MAX_MARKS) {
    return (
      <span aria-hidden="true" className="h-1.25 overflow-hidden rounded-pill bg-line-strong">
        <span
          className={cn("block h-full bg-success", stale && "opacity-50")}
          style={{ width: `${(pool.available / total) * 100}%` }}
        />
      </span>
    );
  }
  return (
    <span aria-hidden="true" className="flex gap-0.75">
      {pool.accounts.map((account, index) => (
        <span
          className={cn(
            "h-1.25 flex-1 rounded-pill",
            index < pool.available ? "bg-success" : "bg-line-strong",
            stale && "opacity-50"
          )}
          key={account.id}
        />
      ))}
    </span>
  );
}

function PoolLine({ pool, stale }: { pool: AccountPool; stale: boolean }) {
  const empty = pool.available === 0;
  return (
    <li className="col-span-full grid grid-cols-subgrid items-center">
      <KindIcon aria-hidden="true" className="size-4" kind={pool.provider} tone="default" />
      <span className="truncate text-fg">{providerName(pool.provider)}</span>
      <AccountMarks pool={pool} stale={stale} />
      <span
        className={cn(
          "text-end whitespace-nowrap",
          empty && !stale ? "text-warning" : "text-muted-foreground"
        )}
      >
        {empty && pool.returnsAt
          ? `Back in ${formatWait(pool.returnsAt)}`
          : `${pool.available} of ${pool.accounts.length}`}
      </span>
    </li>
  );
}

function PinnedAccount({
  account,
  label,
  stale,
}: {
  account: UsageAccount;
  label: string;
  stale: boolean;
}) {
  const limit = rowLimit(account, "week");
  if (!limit) return null;
  return (
    <div className="flex flex-col gap-2 border-b border-line px-3.5 py-3">
      <span className="flex items-baseline justify-between gap-3">
        <span className="truncate font-medium text-fg-strong">{label}</span>
        <span className={cn("font-medium", limitInk(limit.remaining, stale))}>
          {limitText(limit)}
        </span>
      </span>
      <QuotaBar label={limit.label} remaining={limit.remaining} stale={stale} />
      <span className="flex justify-between gap-3 text-meta text-muted-foreground">
        <span>{limit.label}</span>
        <span>{limit.resetsAt ? `Resets in ${formatWait(limit.resetsAt)}` : "No reset time"}</span>
      </span>
    </div>
  );
}

function ProviderLine({ account, stale }: { account: UsageAccount; stale: boolean }) {
  const limit = tightestLimit(account);
  return (
    <li className="col-span-full grid grid-cols-subgrid items-center">
      <KindIcon aria-hidden="true" className="size-4" kind={account.provider} tone="default" />
      <span className="truncate text-fg">{signInName(account)}</span>
      {limit ? (
        <>
          <span className="truncate text-meta text-muted-foreground">{limit.label}</span>
          <QuotaBar label={limit.label} remaining={limit.remaining} stale={stale} />
          <span
            className={cn(
              "text-end font-medium",
              limitInk(limit.remaining, stale || account.state === "failed")
            )}
          >
            {limit.remaining}%
          </span>
        </>
      ) : (
        <span className="col-span-3 text-end text-muted-foreground">
          {account.balance ?? "No reading"}
        </span>
      )}
    </li>
  );
}

function StaleLine({ text, readAt }: { text: string; readAt: number }) {
  return (
    <p className="flex items-center gap-2 border-b border-line px-3.5 py-2.5">
      <Icon as={Unplug} className="size-3.5 shrink-0 text-warning" />
      <span className="min-w-0 flex-1 truncate text-fg">{text}</span>
      <span className="text-meta text-muted-foreground">Read at {formatClock(readAt)}</span>
    </p>
  );
}

function DirectCard({ model, stale }: { model: UsageAccountsModel; stale: boolean }) {
  return (
    <div className="flex w-80 max-w-full flex-col tabular-nums">
      {stale ? <StaleLine readAt={model.readAt} text="CompozyOS unavailable" /> : null}
      <div className="flex flex-col gap-2.5 px-3.5 py-3">
        <p className="text-meta text-muted-foreground">Lowest limit of each provider</p>
        <ul className="grid grid-cols-[auto_minmax(0,1fr)_auto_4rem_auto] gap-x-2.5 gap-y-2.5">
          {model.accounts.map(account => (
            <ProviderLine account={account} key={account.id} stale={stale} />
          ))}
        </ul>
      </div>
    </div>
  );
}

export function UsageTrayCard({ model }: { model: UsageAccountsModel }) {
  if (model.proxy === "loading") {
    return <p className="px-3.5 py-2.5">{model.direct ? "Reading usage…" : "Reading accounts…"}</p>;
  }
  if (model.proxy === "no-key") {
    return <p className="px-3.5 py-2.5">Add the management key to see accounts</p>;
  }
  const stale = model.proxy === "offline";
  if (model.direct) return <DirectCard model={model} stale={stale} />;
  return (
    <div className="flex w-75 max-w-full flex-col tabular-nums">
      {stale ? <StaleLine readAt={model.readAt} text="The proxy does not answer" /> : null}
      {model.pinned ? (
        <PinnedAccount
          account={model.pinned}
          label={model.labels[model.pinned.id]!}
          stale={stale}
        />
      ) : null}
      <div className="flex flex-col gap-2.5 px-3.5 py-3">
        <p className="flex items-baseline justify-between gap-3 text-meta text-muted-foreground">
          <span>Accounts available</span>
          <span>
            {model.available} of {model.total}
          </span>
        </p>
        <ul className="grid grid-cols-[auto_minmax(0,1fr)_5rem_auto] gap-x-2.5 gap-y-2.5">
          {model.proxied.map(pool => (
            <PoolLine key={pool.provider} pool={pool} stale={stale} />
          ))}
        </ul>
      </div>
    </div>
  );
}
