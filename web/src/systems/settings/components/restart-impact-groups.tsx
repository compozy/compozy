import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import {
  Bot,
  Eye,
  Info,
  MessageCircleQuestion,
  MessageSquare,
  Repeat,
  ShieldQuestion,
  SquareTerminal,
  Zap,
  type LucideIcon,
} from "@compozy/ui/icons";
import { useState } from "react";

import { Button, cn, HelpTip, Pill, Skeleton, SkeletonRegion, StateGlyph } from "@compozy/ui";

import { isSingular } from "@/lib/plural";

import {
  RESTART_EFFECTS,
  restartGroupText,
  restartItemKey,
  restartItemLabel,
  restartItemPlace,
  unlistedItemCount,
  type RestartGroupText,
} from "../lib/restart-impact-view";
import type { RestartImpact, RestartImpactItem } from "../types";

const VISIBLE_ROWS = 4;

const ITEM_ICONS: Record<string, LucideIcon> = {
  terminal: SquareTerminal,
  question: MessageCircleQuestion,
  permission: ShieldQuestion,
  monitor: Eye,
  input: MessageSquare,
  subagent: Bot,
  loop: Repeat,
  automation: Zap,
};

export interface RestartImpactGroupsProps {
  impact: RestartImpact;
  /** Keys of the items that arrived while the dialog was open. */
  added: ReadonlySet<string>;
}

/** What ends, what continues, what comes back and what waits, in that order. */
export function RestartImpactGroups({ impact, added }: RestartImpactGroupsProps) {
  const locale = useLocale();
  const hidden = impact.hidden.items;
  const hiddenValues = { count: hidden.toLocaleString(locale) };
  return (
    <>
      {/* The region stays mounted, because a screen reader announces only a change inside it. */}
      <p
        className={cn(
          "flex items-center gap-2 text-small-body text-fg-2",
          added.size === 0 && "sr-only"
        )}
        role="status"
      >
        {added.size > 0 ? (
          <>
            <Info aria-hidden="true" className="size-3.5 shrink-0 text-info" />
            {m.restart_list_changed({}, { locale })}
          </>
        ) : null}
      </p>
      {RESTART_EFFECTS.map(effect => (
        <ImpactGroup
          added={added}
          count={impact.counts[effect]}
          effect={effect}
          items={impact.items.filter(item => item.effect === effect)}
          key={effect}
          text={restartGroupText(effect, locale)}
          unlisted={unlistedItemCount(impact, effect)}
        />
      ))}
      {hidden > 0 ? (
        <p className="text-meta text-muted-foreground" data-testid="restart-dialog-hidden">
          {isSingular(hidden, locale)
            ? m.restart_hidden_one(hiddenValues, { locale })
            : m.restart_hidden_other(hiddenValues, { locale })}
        </p>
      ) : null}
    </>
  );
}

function ImpactGroup({
  effect,
  text,
  count,
  unlisted,
  items,
  added,
}: {
  effect: string;
  text: RestartGroupText;
  count: number;
  unlisted: number;
  items: readonly RestartImpactItem[];
  added: ReadonlySet<string>;
}) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  if (items.length === 0) return null;
  const rest = items.length - VISIBLE_ROWS;
  // One row behind a button costs the same height as the button.
  const folds = rest > 1;
  const shown = folds && !expanded ? items.slice(0, VISIBLE_ROWS) : items;
  const unlistedValues = { count: unlisted.toLocaleString(locale) };
  return (
    <section className="flex flex-col gap-1" data-testid={`restart-dialog-${effect}`}>
      <div className="flex items-center gap-1.5">
        <h3 className="text-small-body font-medium text-fg-strong">{text.title}</h3>
        <span className="text-meta text-muted-foreground tabular-nums">
          {count.toLocaleString(locale)}
        </span>
        <HelpTip label={m.restart_about_group({ group: text.title }, { locale })} side="top">
          {text.help}
        </HelpTip>
      </div>
      <ul className="flex flex-col divide-y divide-line-soft">
        {shown.map(item => (
          <ImpactRow
            isNew={added.has(restartItemKey(item))}
            item={item}
            key={restartItemKey(item)}
          />
        ))}
      </ul>
      {unlisted > 0 && (expanded || !folds) ? (
        <p className="text-meta text-muted-foreground">
          {isSingular(unlisted, locale)
            ? m.restart_not_listed_one(unlistedValues, { locale })
            : m.restart_not_listed_other(unlistedValues, { locale })}
        </p>
      ) : null}
      {folds ? (
        <Button
          aria-expanded={expanded}
          className="self-start"
          onClick={() => setExpanded(value => !value)}
          size="sm"
          type="button"
          variant="ghost"
        >
          {expanded
            ? m.restart_show_fewer({}, { locale })
            : m.restart_show_more({ count: (rest + unlisted).toLocaleString(locale) }, { locale })}
        </Button>
      ) : null}
    </section>
  );
}

function ImpactRow({ item, isNew }: { item: RestartImpactItem; isNew: boolean }) {
  const locale = useLocale();
  const label = restartItemLabel(item, locale);
  const place = restartItemPlace(item);
  const Icon = ITEM_ICONS[item.kind] ?? Info;
  return (
    <li className="flex min-h-11 min-w-0 items-center gap-3 py-1.5">
      <span className="grid size-4 shrink-0 place-items-center">
        {item.kind === "turn" ? (
          <StateGlyph size="md" state="running" still />
        ) : (
          <Icon aria-hidden="true" className="size-3.5 text-subtle" />
        )}
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span
          className={cn(
            "truncate text-small-body text-fg-strong",
            item.kind === "terminal" ? "font-mono" : "font-medium"
          )}
          title={label}
        >
          {label}
        </span>
        {place ? <span className="truncate text-meta text-muted-foreground">{place}</span> : null}
      </span>
      {isNew ? (
        <Pill className="shrink-0" form="plain" size="sm" tone="info">
          {m.restart_new_item({}, { locale })}
        </Pill>
      ) : null}
    </li>
  );
}

function RowSkeleton() {
  return (
    <div className="flex h-11 items-center gap-3">
      <Skeleton className="size-4" />
      <div className="flex flex-1 flex-col gap-1.5">
        <Skeleton className="h-3 w-44" />
        <Skeleton className="h-2.5 w-28" />
      </div>
    </div>
  );
}

export function RestartImpactSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion
      className="flex flex-col gap-5"
      label={m.restart_checking_label({}, { locale })}
    >
      {[1, 2].map(group => (
        <div className="flex flex-col gap-2" key={group}>
          <Skeleton className="h-3.5 w-20" />
          {Array.from({ length: group }, (_, row) => (
            <RowSkeleton key={row} />
          ))}
        </div>
      ))}
    </SkeletonRegion>
  );
}
