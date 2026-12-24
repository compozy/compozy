import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { Button, cn, Time } from "@compozy/ui";
import { ChevronDown, ChevronRight, Hand, OctagonX } from "@compozy/ui/icons";
import { useId, useState } from "react";

import type { NeedEntry } from "../../../lib/team-run/needs";
import { UnavailableSessions } from "../../blocks/attention-unavailable";
import { MemberMark } from "../parts/member-mark";
import { SectionHead } from "../parts/section-head";

function EntryGlyph({ kind }: { kind: NeedEntry["kind"] }) {
  const Icon = kind === "stopped" ? OctagonX : Hand;
  return (
    <Icon
      aria-hidden="true"
      className={cn("size-3.5 shrink-0", kind === "stopped" ? "text-destructive" : "text-attn")}
    />
  );
}

/** Who asks and since when. */
function EntryOrigin({ entry, withMember }: { entry: NeedEntry; withMember: boolean }) {
  const member = withMember ? entry.member : undefined;
  if (!member && entry.since === undefined) return null;
  return (
    <span className="flex min-w-0 items-center gap-1 text-micro leading-tight text-subtle">
      {member ? <span className="truncate">{member}</span> : null}
      {member && entry.since !== undefined ? <span aria-hidden="true">·</span> : null}
      {entry.since === undefined ? null : (
        <Time className="shrink-0" iso={new Date(entry.since).toISOString()} />
      )}
    </span>
  );
}

function ClosedEntry({ entry, onOpen }: { entry: NeedEntry; onOpen: () => void }) {
  return (
    <button
      aria-expanded={false}
      className="flex min-h-11 w-full items-center gap-2.5 px-3 py-1.5 text-left outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset"
      data-testid={`team-need-row-${entry.id}`}
      onClick={onOpen}
      type="button"
    >
      <EntryGlyph kind={entry.kind} />
      {entry.member ? <MemberMark name={entry.member} size={20} /> : null}
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-small-body leading-snug font-medium text-fg-strong">
          {entry.title}
        </span>
        <EntryOrigin entry={entry} withMember />
      </span>
      <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
    </button>
  );
}

interface OpenEntryProps {
  entry: NeedEntry;
  position: string | null;
  /** The operator works in this item. */
  onEnter: () => void;
  onClose: () => void;
}

function OpenEntry({ entry, position, onEnter, onClose }: OpenEntryProps) {
  const locale = useLocale();
  const titleId = useId();
  const title = entry.ownTitle ? (entry.member ?? entry.title) : entry.title;
  return (
    <div
      aria-labelledby={titleId}
      className="flex min-w-0 flex-col gap-2.5 p-3"
      data-testid={`team-need-${entry.id}`}
      onFocusCapture={onEnter}
      role="group"
    >
      <div className="flex min-w-0 items-start gap-2.5">
        <span className="mt-0.5 shrink-0">
          <EntryGlyph kind={entry.kind} />
        </span>
        {entry.member ? <MemberMark name={entry.member} size={22} /> : null}
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span
            className="text-small-body leading-snug font-medium wrap-anywhere text-fg-strong"
            id={titleId}
          >
            {title}
          </span>
          <EntryOrigin entry={entry} withMember={!entry.ownTitle} />
        </span>
        {position ? (
          <>
            <span className="shrink-0 text-micro leading-5 text-subtle tabular-nums">
              {position}
            </span>
            <Button
              aria-expanded
              aria-label={m.swarm_overview_fold_need({ title: entry.title }, { locale })}
              className="shrink-0"
              onClick={onClose}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <ChevronDown aria-hidden="true" className="size-3.5" />
            </Button>
          </>
        ) : null}
      </div>
      <div
        className={cn(
          "min-w-0",
          // The controls of a session bring their own card. The list is the card here.
          entry.ownTitle &&
            "-mx-3 -mb-3 border-t border-line-soft [&_[data-slot=dock]]:rounded-none [&_[data-slot=dock]]:bg-transparent [&_[data-slot=dock]]:shadow-none"
        )}
      >
        {entry.content}
      </div>
    </div>
  );
}

function positionLabel(index: number, total: number, locale: Locale): string | null {
  return total > 1
    ? m.swarm_overview_count_of_total({ count: index + 1, total }, { locale })
    : null;
}

export interface NeedsYouProps {
  /** In the order of the program (R4). */
  entries: readonly NeedEntry[];
  /** Sessions that this panel cannot read, so their requests cannot show. */
  unavailable?: number;
  /** The item that another surface asked to show. Without it in the list, no other item opens. */
  first?: string;
}

/**
 * One surface for everything that waits for the operator. The first item is open. An item that the
 * operator works in stays open when a new one comes before it.
 */
export function NeedsYou({ entries, unavailable = 0, first }: NeedsYouProps) {
  const locale = useLocale();
  // `undefined` is no choice of the operator yet. `null` is a list that the operator folded.
  const [choice, setSelected] = useState<string | null | undefined>(undefined);
  const selected = choice === undefined ? first : choice;
  if (entries.length === 0) {
    return unavailable > 0 ? <UnavailableSessions count={unavailable} /> : null;
  }
  const known = entries.some(entry => entry.id === selected);
  const missing = choice === undefined && first !== undefined && !known;
  const openId = known || missing || selected === null ? selected : entries[0]?.id;
  const title = m.swarm_overview_needs_you({}, { locale });
  return (
    <section aria-label={title} className="flex flex-col gap-2" data-testid="team-needs">
      <SectionHead attention count={entries.length} icon={Hand} title={title} />
      <ul className="m-0 flex list-none flex-col divide-y divide-line-soft overflow-hidden rounded-lg bg-card p-0 shadow-card">
        {entries.map((entry, index) => (
          <li className="min-w-0" key={entry.id}>
            {(entries.length === 1 && !missing) || entry.id === openId ? (
              <OpenEntry
                entry={entry}
                onClose={() => setSelected(null)}
                onEnter={() => setSelected(entry.id)}
                position={positionLabel(index, entries.length, locale)}
              />
            ) : (
              <ClosedEntry entry={entry} onOpen={() => setSelected(entry.id)} />
            )}
          </li>
        ))}
      </ul>
      {unavailable > 0 ? <UnavailableSessions count={unavailable} /> : null}
    </section>
  );
}
