/** One group of deliveries: confirmed by the daemon, or only stated by the agent. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertAction,
  AlertTitle,
  Button,
  Panel,
  Section,
  Skeleton,
  SkeletonRegion,
} from "@compozy/ui";

import type { DeliveryGroup } from "../../hooks/use-agent-deliveries";
import { DeliveryRow } from "./delivery-row";

const PLACEHOLDERS = ["a", "b", "c"] as const;

function DeliveryGroupLoading({ label }: { label: string }) {
  const locale = useLocale();
  return (
    <SkeletonRegion label={m.agent_deliveries_loading({ group: label }, { locale })}>
      {PLACEHOLDERS.map(row => (
        <div className="flex flex-col gap-2 border-b border-line-soft px-4 py-3" key={row}>
          <Skeleton className="h-3.5 w-3/5" />
          <Skeleton className="h-3 w-2/5" />
        </div>
      ))}
    </SkeletonRegion>
  );
}

function DeliveryGroupFailed({ group, label }: { group: DeliveryGroup; label: string }) {
  const locale = useLocale();
  return (
    <Alert variant="destructive">
      <AlertTitle>
        {group.rows.length > 0
          ? m.agent_deliveries_partial({}, { locale })
          : m.agent_deliveries_failed({}, { locale })}
      </AlertTitle>
      <AlertAction>
        <Button
          aria-label={m.agent_deliveries_retry_group({ group: label }, { locale })}
          onClick={group.retry}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.agent_try_again({}, { locale })}
        </Button>
      </AlertAction>
    </Alert>
  );
}

function DeliveryGroupRows({ group, label }: { group: DeliveryGroup; label: string }) {
  const locale = useLocale();
  if (group.total === 0) {
    return (
      <p className="px-4 py-3 text-small-body text-muted-foreground">
        {m.agent_deliveries_group_empty({}, { locale })}
      </p>
    );
  }
  return (
    <ul aria-label={label} className="divide-y divide-line-soft">
      {group.rows.map(delivery => (
        <DeliveryRow delivery={delivery} key={delivery.id} unavailable={group.unavailable} />
      ))}
    </ul>
  );
}

export function DeliveryGroupSection({
  group,
  label,
  note,
  testId,
}: {
  group: DeliveryGroup;
  label: string;
  note: string;
  testId: string;
}) {
  const locale = useLocale();
  return (
    <Section
      count={group.total?.toLocaleString(locale)}
      data-testid={testId}
      label={label}
      note={note}
    >
      {group.failed ? <DeliveryGroupFailed group={group} label={label} /> : null}
      {group.loading || group.total !== null ? (
        <Panel bodyClassName="p-0" className="overflow-hidden">
          {group.loading ? (
            <DeliveryGroupLoading label={label} />
          ) : (
            <DeliveryGroupRows group={group} label={label} />
          )}
        </Panel>
      ) : null}
      {group.hasMore && !group.failed ? (
        <Button
          aria-label={m.agent_deliveries_more_group({ group: label }, { locale })}
          className="mt-3 self-start"
          disabled={group.loadingMore}
          onClick={group.loadMore}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.agent_deliveries_more({}, { locale })}
        </Button>
      ) : null}
    </Section>
  );
}
