import * as m from "@compozy/i18n/messages/session_background";
import * as cards from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Button, Dock, Time } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";

import type { ExternalOperation } from "../adapters/uncertain-operations-api";
import type { CompanionUncertain } from "../hooks/use-companion-uncertain";
import { humanizeToolId } from "../lib/tool-labels";

interface UncertainProps {
  item: ExternalOperation;
  model: CompanionUncertain;
}

function UncertainQuestion({ item, model }: UncertainProps) {
  const locale = useLocale();
  const busy = Boolean(model.busyId);
  return (
    <>
      <div className="flex min-w-0 items-center gap-2 text-small-body font-medium text-destructive">
        <TriangleAlert aria-hidden className="size-4 shrink-0" />
        {cards.transcript_cards_held_uncertain({}, { locale })}
      </div>
      <div className="min-w-0 text-small-body wrap-anywhere">
        <div className="flex flex-wrap items-baseline gap-x-2 text-muted-foreground">
          {humanizeToolId(item.tool_id)}
          <Time iso={item.sent_at ?? item.created_at} />
        </div>
        {item.target ? <p className="font-medium text-fg-strong">{item.target}</p> : null}
        {item.content ? <p>{item.content}</p> : null}
      </div>
      {model.failureId === item.id ? (
        <p role="status" className="text-small-body text-destructive">
          {m.session_background_uncertain_failed({}, { locale })}
        </p>
      ) : null}
      {model.onResolve ? (
        <div className="flex flex-wrap gap-1.5" aria-busy={model.busyId === item.id}>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => model.onResolve?.(item, true)}
          >
            {m.session_background_uncertain_sent({}, { locale })}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => model.onResolve?.(item, false)}
          >
            {m.session_background_uncertain_not_sent({}, { locale })}
          </Button>
        </div>
      ) : null}
    </>
  );
}

export function UncertainActionRow(props: UncertainProps) {
  return (
    <div
      data-testid="uncertain-action-row"
      className="flex min-w-0 flex-col gap-2 rounded-md bg-card p-3 shadow-card"
    >
      <UncertainQuestion {...props} />
    </div>
  );
}

export function UncertainActionDock(props: UncertainProps) {
  const locale = useLocale();
  return (
    <Dock
      data-testid="uncertain-action-dock"
      role="region"
      aria-label={cards.transcript_cards_held_uncertain({}, { locale })}
      aria-live="polite"
    >
      <UncertainQuestion {...props} />
    </Dock>
  );
}
