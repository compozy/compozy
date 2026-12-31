/**
 * Usage (S3 and S4), in the layout of the AI Quotas app: head, provider tabs, control line,
 * accounts or reset windows, foot. The menu bar popover and the Usage window render the same
 * panel, and it keeps this layout without a proxy.
 */
import { ArrowUpRight, KeyRound, Search, TriangleAlert, Unplug } from "@compozy/ui/icons";

import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  Icon,
  Skeleton,
  Spinner,
  StatusDot,
  cn,
} from "@compozy/ui";

import { AccountRow, BlockedRow } from "./account-row";
import { formatClock, formatWait } from "./format";
import type { UsageAccountsModel } from "./hooks/use-usage-accounts";
import { providerName, type AccountPool, type UsageAccount } from "./model";
import { QuietProviders } from "./quiet-providers";
import { ResetWindows } from "./reset-windows";
import { UsageEmpty } from "./usage-empty";
import { ControlLine, ProviderTabs, UsagePanelHead } from "./usage-panel-head";

function PoolHead({ pool, alone }: { pool: AccountPool; alone: boolean }) {
  // A provider that cannot be read has no count: its row gives the reason.
  if (alone && pool.accounts.every(account => account.state === "blocked")) {
    return (
      <h3 className="px-4 pt-4 pb-1 text-meta font-medium text-fg-2">
        {providerName(pool.provider)}
      </h3>
    );
  }
  if (pool.source === "direct" && !alone) {
    return (
      <h3 className="px-4 pt-4 pb-1 text-meta text-muted-foreground">
        <span className="font-medium text-fg-2">{providerName(pool.provider)}</span> · Direct
        sign-in
      </h3>
    );
  }
  const empty = pool.available === 0;
  return (
    <h3 className="flex items-center gap-1.5 px-4 pt-4 pb-1 text-meta text-muted-foreground tabular-nums">
      <span className="font-medium text-fg-2">{providerName(pool.provider)}</span>
      <span aria-hidden="true">·</span>
      {empty ? (
        <span className="flex items-center gap-1 text-fg">
          <TriangleAlert aria-hidden="true" className="size-3 text-warning" />
          None available
          {pool.returnsAt ? ` · first returns in ${formatWait(pool.returnsAt)}` : null}
        </span>
      ) : (
        <span>
          {pool.available} of {pool.accounts.length} available
        </span>
      )}
    </h3>
  );
}

function AccountRows({
  model,
  accounts,
}: {
  model: UsageAccountsModel;
  accounts: readonly UsageAccount[];
}) {
  const offline = model.proxy === "offline";
  return (
    <ul className="divide-y divide-line">
      {accounts.map(account => (
        <li key={account.id}>
          {account.state === "blocked" ? (
            <BlockedRow
              account={account}
              disabled={offline}
              label={model.labels[account.id]!}
              onAction={() => model.unblock(account.id)}
            />
          ) : (
            <AccountRow
              account={account}
              alone={model.direct}
              label={model.labels[account.id]!}
              offline={offline}
              onRefresh={() => model.refresh(1)}
              onTest={() => model.runTest(account.id)}
              onToggle={() => model.toggleRow(account.id)}
              onTogglePin={() => model.togglePin(account.id)}
              open={model.openId === account.id}
              period={model.period}
              pinned={model.pinned?.id === account.id}
              test={model.test?.id === account.id ? model.test.state : null}
            />
          )}
        </li>
      ))}
    </ul>
  );
}

function AccountList({ model, className }: { model: UsageAccountsModel; className?: string }) {
  if (model.shown.length === 0) {
    return (
      <div className={cn("grid min-h-48 flex-1 place-items-center", className)}>
        <Empty
          action={
            <Button onClick={() => model.setQuery(null)} size="sm" variant="outline">
              Clear search
            </Button>
          }
          icon={Search}
          size="compact"
          title={`No account matches “${model.query ?? ""}”`}
        />
      </div>
    );
  }
  // The head counts the pool, not the search result.
  const poolOf = (pool: AccountPool) =>
    model.pools.find(item => item.provider === pool.provider && item.source === pool.source)!;
  return (
    <div className={cn("min-h-0 flex-1 overflow-y-auto pb-2 [scrollbar-width:thin]", className)}>
      {model.shown.map(pool => (
        <section aria-label={providerName(pool.provider)} key={`${pool.source}-${pool.provider}`}>
          <PoolHead alone={model.direct} pool={poolOf(pool)} />
          <AccountRows accounts={pool.accounts} model={model} />
        </section>
      ))}
      {model.tab === "all" && !model.query ? <QuietProviders providers={model.quiet} /> : null}
    </div>
  );
}

/** Without a proxy the only thing that can stop answering is CompozyOS, and it reconnects alone. */
function UnavailableNotice() {
  return (
    <Alert className="mx-4 mt-2 w-auto shrink-0" variant="warning">
      <Icon as={Unplug} />
      <AlertTitle>CompozyOS unavailable</AlertTitle>
      <AlertDescription>Showing the last usage this window received.</AlertDescription>
    </Alert>
  );
}

function OfflineNotice({ model }: { model: UsageAccountsModel }) {
  return (
    <Alert className="mx-4 mt-3 w-auto shrink-0" variant="warning">
      <Icon as={Unplug} />
      <AlertTitle>The proxy does not answer</AlertTitle>
      <AlertDescription>
        New sessions cannot start with its providers. These numbers are from{" "}
        {formatClock(model.readAt)}.
      </AlertDescription>
      <AlertAction>
        <Button onClick={model.reconnect} size="sm" variant="outline">
          Check again
        </Button>
      </AlertAction>
    </Alert>
  );
}

function NoKey() {
  return (
    <div className="grid min-h-56 place-items-center px-6 py-4">
      <Empty
        action={
          <Button size="sm" variant="outline">
            Add management key
          </Button>
        }
        description="Sessions already use the proxy. CompozyOS needs its management key to show accounts and limits."
        icon={KeyRound}
        size="compact"
        title="Accounts are not visible"
      />
    </div>
  );
}

const SKELETON_NAMES = ["w-40", "w-32", "w-44", "w-36", "w-40", "w-28"];

function LoadingRows({ wide }: { wide: boolean }) {
  return (
    <div
      aria-busy="true"
      aria-label="Loading accounts"
      className={cn("flex-1 pt-3", wide && "@4xl/usage:max-w-1/2")}
      role="status"
    >
      <div aria-hidden="true" className="flex gap-4 border-b border-line px-4 pb-3">
        {["w-10", "w-18", "w-24", "w-16"].map(width => (
          <Skeleton className={cn("h-4", width)} key={width} />
        ))}
      </div>
      {SKELETON_NAMES.map((width, index) => (
        <div
          aria-hidden="true"
          className="flex items-center gap-3 px-4 py-3.5"
          // The placeholders never reorder.
          key={`${width}-${SKELETON_NAMES.length - index}`}
        >
          <Skeleton className="size-5.5 rounded-pill" />
          <span className="flex flex-1 flex-col gap-2">
            <Skeleton className={cn("h-3.5", width)} />
            <Skeleton className="h-3 w-20" />
          </span>
          <Skeleton className="h-3.5 w-34" />
        </div>
      ))}
    </div>
  );
}

function FootStatus({ model }: { model: UsageAccountsModel }) {
  if (model.proxy === "loading") {
    return <span>{model.direct ? "Reading usage…" : "Reading accounts…"}</span>;
  }
  if (model.proxy === "no-key") {
    return (
      <>
        <StatusDot className="shrink-0" size="sm" tone="success" />
        Proxy connected
      </>
    );
  }
  if (model.proxy === "offline") {
    return (
      <>
        <StatusDot className="shrink-0" size="sm" tone="warning" />
        Offline · last known data
      </>
    );
  }
  if (model.reading > 0) {
    return (
      <>
        <Spinner aria-hidden="true" className="size-3" />
        {model.reading} left
      </>
    );
  }
  return (
    <>
      <StatusDot
        className="shrink-0"
        size="sm"
        tone={model.attention > 0 ? "warning" : "success"}
      />
      <span className="truncate">
        <span className={cn(model.attention > 0 && "@max-[26rem]/usage:hidden")}>
          Updated {formatClock(model.readAt)}
          {model.attention > 0 ? " · " : null}
        </span>
        {model.attention > 0
          ? `${model.attention} ${model.attention === 1 ? "needs" : "need"} attention`
          : null}
      </span>
    </>
  );
}

function PanelFoot({
  model,
  onOpenUsage,
}: {
  model: UsageAccountsModel;
  onOpenUsage?: () => void;
}) {
  return (
    <footer className="flex min-h-11 shrink-0 items-center gap-1 border-t border-line ps-4 pe-2">
      <span
        className="flex min-w-0 flex-1 items-center gap-2 truncate text-meta text-muted-foreground tabular-nums"
        role="status"
      >
        <FootStatus model={model} />
      </span>
      {onOpenUsage ? (
        <Button onClick={onOpenUsage} size="sm" variant="quiet">
          Open Usage
        </Button>
      ) : null}
      {model.direct ? null : (
        <Button size="sm" variant="quiet">
          Open proxy
          <Icon as={ArrowUpRight} />
        </Button>
      )}
    </footer>
  );
}

/** The accounts or the reset windows; both side by side in a window with the room. */
function PanelColumns({ model, wide }: { model: UsageAccountsModel; wide: boolean }) {
  // One pane says that the search has no result, also when the window becomes wide.
  const noMatch = model.shown.length === 0;
  const accounts = noMatch || model.view === "accounts";
  return (
    <div
      className={cn(
        "flex min-h-0 flex-1 border-t border-line",
        wide && "@4xl/usage:divide-x @4xl/usage:divide-line"
      )}
    >
      <div
        className={cn(
          "flex min-h-0 min-w-0 flex-1 flex-col",
          !accounts && "hidden",
          wide && "@4xl/usage:flex"
        )}
      >
        <AccountList model={model} />
      </div>
      {noMatch ? null : (
        <div
          className={cn(
            "min-h-0 min-w-0 flex-1 flex-col pt-2",
            accounts ? "hidden" : "flex",
            wide && "@4xl/usage:flex"
          )}
        >
          <ResetWindows model={model} />
        </div>
      )}
    </div>
  );
}

function PanelBody({ model, wide }: { model: UsageAccountsModel; wide: boolean }) {
  if (model.empty) return <UsageEmpty reason={model.empty} />;
  if (model.proxy === "loading") return <LoadingRows wide={wide} />;
  if (model.proxy === "no-key") {
    return (
      <div className="min-h-0 flex-1 overflow-y-auto [scrollbar-width:thin]">
        <div className={cn(wide && "mx-auto w-full max-w-176")}>
          <NoKey />
          {model.shown.length > 0 ? <AccountList className="flex-none" model={model} /> : null}
        </div>
      </div>
    );
  }
  return (
    <>
      <ProviderTabs model={model} />
      {model.proxy === "offline" ? (
        model.direct ? (
          <UnavailableNotice />
        ) : (
          <OfflineNotice model={model} />
        )
      ) : null}
      <ControlLine both={wide} model={model} />
      <PanelColumns model={model} wide={wide} />
    </>
  );
}

export function UsagePanel({
  model,
  title,
  wide = false,
  onOpenUsage,
  className,
}: {
  model: UsageAccountsModel;
  title: React.ReactNode;
  /** The Usage window: two columns when it has the room. */
  wide?: boolean;
  onOpenUsage?: () => void;
  className?: string;
}) {
  const hasAccounts = !model.empty && (model.proxy === "connected" || model.proxy === "offline");
  return (
    <section
      aria-label="Usage"
      className={cn("@container/usage flex min-h-0 min-w-0 flex-col", className)}
    >
      <UsagePanelHead hasAccounts={hasAccounts} model={model} title={title} />
      <PanelBody model={model} wide={wide} />
      {model.empty ? null : <PanelFoot model={model} onOpenUsage={onOpenUsage} />}
    </section>
  );
}
