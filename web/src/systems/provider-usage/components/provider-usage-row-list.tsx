import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Search, TriangleAlert } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import { Button, Empty } from "@compozy/ui";

import type { ProviderAccountTest } from "../hooks/use-provider-proxy";
import type { ProviderUsagePanelModel } from "../hooks/use-provider-usage-panel-model";
import { formatWait } from "../lib/format";
import { PROVIDER_USAGE_ALL_TAB, type ProviderUsageGroup } from "../lib/groups";
import { isProxySilent } from "../lib/proxy-state";
import type { ProviderUsageRowAction } from "../lib/status";

import { ProviderUsageQuietProviders } from "./provider-usage-quiet-providers";
import { ProviderUsageRow } from "./provider-usage-row";

/** How many sign-ins of the group can work now, or when the first one returns. */
function GroupCount({ group, now }: { group: ProviderUsageGroup; now: number }) {
  const locale = useLocale();
  const count = (value: number) => value.toLocaleString(locale);
  const wait = formatWait(group.returnsAt, now, locale);
  if (group.available === 0) {
    return (
      <span className="flex min-w-0 items-center gap-1 text-fg">
        <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
        {wait
          ? m.web_core_usage_none_available_until({ wait }, { locale })
          : m.web_core_usage_none_available({}, { locale })}
      </span>
    );
  }
  return (
    <span>
      {m.web_core_usage_available_of_total(
        { available: count(group.available), total: count(group.total) },
        { locale }
      )}
    </span>
  );
}

function GroupHead({ group, now }: { group: ProviderUsageGroup; now: number }) {
  const locale = useLocale();
  return (
    <h3 className="flex items-center gap-1.5 px-4 pt-4 pb-1 text-meta text-muted-foreground tabular-nums">
      <span className="font-medium text-fg-2">{group.name}</span>
      {/* A provider that cannot be read has no count: its row gives the reason. */}
      {group.direct || !group.unreadable ? <span aria-hidden="true">·</span> : null}
      {group.direct ? <span>{m.web_core_usage_direct_sign_in({}, { locale })}</span> : null}
      {group.direct || group.unreadable ? null : <GroupCount group={group} now={now} />}
    </h3>
  );
}

function groupName({ name, direct }: ProviderUsageGroup, locale: Locale): string {
  return direct ? `${name}, ${m.web_core_usage_direct_sign_in({}, { locale })}` : name;
}

/** Says that the search has no result, in place of the list. */
export function ProviderUsageNoMatch({ model }: { model: ProviderUsagePanelModel }) {
  const locale = useLocale();
  return (
    <div className="grid min-h-48 flex-1 place-items-center">
      <Empty
        action={
          <Button onClick={() => model.setQuery(null)} size="sm" variant="outline">
            {m.web_core_usage_clear_search({}, { locale })}
          </Button>
        }
        icon={Search}
        size="compact"
        title={m.web_core_usage_no_account_matches({ query: model.query ?? "" }, { locale })}
      />
    </div>
  );
}

const NO_PENDING: ReadonlySet<string> = new Set();

export interface ProviderUsageRowListProps {
  model: ProviderUsagePanelModel;
  now: number;
  isMacHost: boolean;
  remoteClient?: boolean;
  unavailable: boolean;
  onAction?: (providerId: string, action: ProviderUsageRowAction) => void;
  pendingProviderIds?: ReadonlySet<string>;
  /** Tests an account that waits for quota. */
  accountTest?: ProviderAccountTest;
}

/** Every sign-in under its provider, one of them open, then the providers without usage. */
export function ProviderUsageRowList({
  model,
  now,
  isMacHost,
  remoteClient,
  unavailable,
  onAction,
  pendingProviderIds = NO_PENDING,
  accountTest,
}: ProviderUsageRowListProps) {
  const locale = useLocale();
  const listRef = useRef<HTMLDivElement>(null);
  const proxySilent = isProxySilent(model.proxy);
  const { revealedId, settleReveal } = model;
  // A reset window opened a row: the focus follows, once the row is on screen.
  useEffect(() => {
    if (revealedId === null) return;
    const rows = listRef.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [];
    const row = [...rows].find(entry => entry.dataset.row === revealedId);
    row?.querySelector("button")?.focus();
    settleReveal();
  }, [revealedId, settleReveal]);

  return (
    <div className="min-h-0 flex-1 overflow-y-auto pb-2 [scrollbar-width:thin]" ref={listRef}>
      {model.shown.map(group => (
        <section aria-label={groupName(group, locale)} key={group.key}>
          <GroupHead group={group} now={now} />
          <ul className="divide-y divide-line">
            {group.rows.map(row => (
              <li key={row.id}>
                <ProviderUsageRow
                  accountTest={proxySilent ? undefined : accountTest}
                  isMacHost={isMacHost}
                  name={model.names.get(row.id)}
                  now={now}
                  onAction={row.proxied && proxySilent ? undefined : onAction}
                  onOpenChange={open => model.setRowOpen(row.id, open)}
                  onTogglePin={() => model.togglePin(row.id)}
                  open={model.openId === row.id}
                  pending={pendingProviderIds.has(row.providerId)}
                  period={model.period}
                  pinned={model.pinnedId === row.id}
                  remoteClient={remoteClient}
                  row={row}
                  unavailable={unavailable}
                />
              </li>
            ))}
          </ul>
        </section>
      ))}
      {model.tab === PROVIDER_USAGE_ALL_TAB && (!model.query || model.total === 0) ? (
        <ProviderUsageQuietProviders
          isMacHost={isMacHost}
          now={now}
          onAction={onAction}
          rows={model.quiet}
        />
      ) : null}
    </div>
  );
}
