/** The deliveries of one agent: what the daemon confirmed, apart from what the agent only stated. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty, PillGroup, type AgentAvatarState } from "@compozy/ui";
import { Inbox } from "@compozy/ui/icons";

import { useAgentDeliveries } from "../../hooks/use-agent-deliveries";
import {
  DELIVERY_KIND_LABELS,
  DELIVERY_PERIOD_LABELS,
  deliveryDay,
} from "../../lib/agent-deliveries-copy";
import {
  DELIVERY_KINDS,
  DELIVERY_PERIODS,
  type DeliveryFilters,
} from "../../lib/agent-deliveries-query";
import type { AgentPayload } from "../../types";
import { EditorHead } from "../agent-editors/editor-head";
import { DeliveryGroupSection } from "./delivery-group";

function DeliveryFilterBar({
  filters,
  onChange,
}: {
  filters: DeliveryFilters;
  onChange: (next: Partial<DeliveryFilters>) => void;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <PillGroup
        aria-label={m.agent_deliveries_filter_kind({}, { locale })}
        className="flex-wrap"
        items={DELIVERY_KINDS.map(value => ({
          value,
          label: DELIVERY_KIND_LABELS[value]({}, { locale }),
        }))}
        onChange={kind => onChange({ kind })}
        size="sm"
        value={filters.kind}
      />
      <PillGroup
        aria-label={m.agent_deliveries_filter_period({}, { locale })}
        className="flex-wrap"
        items={DELIVERY_PERIODS.map(value => ({
          value,
          label: DELIVERY_PERIOD_LABELS[value]({}, { locale }),
        }))}
        onChange={period => onChange({ period })}
        size="sm"
        value={filters.period}
      />
    </div>
  );
}

function DeliveriesEmpty({ filtered, onClear }: { filtered: boolean; onClear: () => void }) {
  const locale = useLocale();
  return (
    <Empty
      action={
        filtered ? (
          <Button onClick={onClear} type="button" variant="secondary">
            {m.agent_clear_filters({}, { locale })}
          </Button>
        ) : undefined
      }
      icon={Inbox}
      title={
        filtered
          ? m.agent_deliveries_no_match({}, { locale })
          : m.agent_deliveries_empty({}, { locale })
      }
    />
  );
}

export function AgentDeliveriesPage({
  agent,
  state,
}: {
  agent: AgentPayload;
  state: AgentAvatarState;
}) {
  const locale = useLocale();
  const page = useAgentDeliveries(agent.name);
  const since = deliveryDay(page.filesSince, locale);
  return (
    <div className="flex flex-col gap-6" data-testid="agent-deliveries-page">
      <EditorHead
        agent={agent}
        state={state}
        subtitle={m.agent_deliveries_subtitle({}, { locale })}
        title={m.agent_deliveries_title({}, { locale })}
      />
      <DeliveryFilterBar filters={page.filters} onChange={page.change} />
      {page.empty ? (
        <DeliveriesEmpty filtered={page.filtered} onClear={page.clear} />
      ) : (
        <>
          <DeliveryGroupSection
            group={page.confirmed}
            label={m.agent_deliveries_confirmed({}, { locale })}
            note={m.agent_deliveries_confirmed_help({}, { locale })}
            testId="agent-deliveries-confirmed"
          />
          <DeliveryGroupSection
            group={page.stated}
            label={m.agent_deliveries_stated({}, { locale })}
            note={m.agent_deliveries_stated_help({}, { locale })}
            testId="agent-deliveries-stated"
          />
        </>
      )}
      {since ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_deliveries_files_since({ date: since }, { locale })}
        </p>
      ) : null}
    </div>
  );
}
