/** One delivery: what it is, where it is, its state now, and the sessions that it came from. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Pill, useRelativeTick } from "@compozy/ui";
import { File, FileText, GitPullRequest } from "@compozy/ui/icons";

import { ExternalLink } from "@/systems/cases";

import { deliveryState } from "../../lib/agent-deliveries-copy";
import { formatRelativeClock } from "../../lib/agent-time";
import type { AgentDelivery } from "../../types";
import { DeliverySources } from "./delivery-sources";

const KIND_ICONS: Record<string, typeof File> = {
  pull_request: GitPullRequest,
  report: FileText,
};

function DeliveryPlace({ delivery }: { delivery: AgentDelivery }) {
  if (delivery.kind === "pull_request") {
    return <ExternalLink className="text-small-body" url={delivery.ref} />;
  }
  if (delivery.ref === delivery.title) return null;
  return (
    <span className="wrap-anywhere font-mono text-mono-id text-muted-foreground select-text">
      {delivery.ref}
    </span>
  );
}

/** When the forge last answered. The state of a pull request is only as new as this. */
function DeliveryCheckedAt({ at }: { at: string }) {
  const locale = useLocale();
  const now = useRelativeTick(at);
  const time = formatRelativeClock(at, now, locale);
  if (!time) return null;
  return (
    <span className="text-meta text-subtle">
      {m.agent_deliveries_checked({ time }, { locale })}
    </span>
  );
}

export function DeliveryRow({
  delivery,
  unavailable,
}: {
  delivery: AgentDelivery;
  unavailable: string;
}) {
  const locale = useLocale();
  const Glyph = KIND_ICONS[delivery.kind] ?? File;
  const state = deliveryState(delivery, unavailable, locale);
  return (
    <li
      className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-2 px-4 py-3 @lg/section:grid-cols-[auto_minmax(0,1fr)_auto]"
      data-testid={`agent-delivery-${delivery.id}`}
    >
      <Glyph aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <div className="flex min-w-0 flex-col gap-1">
        <span className="text-body font-medium wrap-anywhere text-fg-strong">{delivery.title}</span>
        <DeliveryPlace delivery={delivery} />
        <DeliverySources sources={delivery.sources} />
      </div>
      {state ? (
        <div className="col-start-2 flex min-w-0 flex-wrap items-center gap-2 @lg/section:col-start-3 @lg/section:max-w-56 @lg/section:justify-end">
          {state.sentence ? (
            <span className="text-small-body wrap-anywhere text-warning">{state.label}</span>
          ) : (
            <Pill size="sm" tone={state.tone}>
              {state.label}
            </Pill>
          )}
          {delivery.observed_at ? <DeliveryCheckedAt at={delivery.observed_at} /> : null}
        </div>
      ) : null}
    </li>
  );
}
