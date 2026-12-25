import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Checkbox, cn } from "@compozy/ui";
import { Hand } from "@compozy/ui/icons";

import { useLeftItems, type LeftItemView } from "../../../hooks/use-left-items";
import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import type { TeamLeftItem } from "../../../lib/team-run/types";
import { PanelActionNote } from "../../blocks/panel-action-button";
import { CutText } from "../parts/cut-text";
import { SectionHead } from "../parts/section-head";

function LeftDetail({ detail, part }: { detail: string; part?: string }) {
  if (part) {
    return (
      <CutText
        className="text-meta wrap-anywhere text-muted-foreground"
        text={{ text: detail, truncated: true, part }}
      />
    );
  }
  return <span className="text-meta wrap-anywhere text-muted-foreground">{detail}</span>;
}

function LeftRow({ item, onToggle }: { item: LeftItemView; onToggle: () => void }) {
  const locale = useLocale();
  const { actionsDisabled } = usePanelBlockHost();
  return (
    <li className="flex items-start gap-3 px-4 py-3" data-testid={`team-left-${item.id}`}>
      <Checkbox
        aria-busy={item.busy || undefined}
        aria-label={m.swarm_overview_mark_handled({ title: item.title }, { locale })}
        checked={item.handled}
        className="relative mt-0.5 size-4.5 shrink-0 after:absolute after:-inset-2.5"
        disabled={!item.action || actionsDisabled}
        onCheckedChange={onToggle}
        readOnly={item.busy}
      />
      <div className="flex min-w-0 flex-col gap-0.5">
        <span
          className={cn(
            "text-small-body wrap-anywhere",
            item.handled ? "text-subtle" : "text-fg-strong"
          )}
        >
          {item.title}
        </span>
        {item.detail && !item.handled ? <LeftDetail detail={item.detail} part={item.part} /> : null}
        {item.action ? <PanelActionNote actionId={item.action.id} /> : null}
      </div>
    </li>
  );
}

/** What only a person can do after the end. Only the operator marks an item (R5). */
export function LeftForYou({ items }: { items: readonly TeamLeftItem[] }) {
  const locale = useLocale();
  const left = useLeftItems(items);
  if (items.length === 0) return null;
  const open = left.items.filter(item => !item.handled).length;
  const title = m.swarm_overview_left_for_you({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-2" data-testid="team-left">
      <SectionHead attention={open > 0} count={open} icon={Hand} title={title} />
      <ul className="m-0 flex list-none flex-col divide-y divide-line-soft rounded-lg bg-card p-0 shadow-card">
        {left.items.map(item => (
          <LeftRow item={item} key={item.id} onToggle={() => left.toggle(item)} />
        ))}
      </ul>
    </section>
  );
}
