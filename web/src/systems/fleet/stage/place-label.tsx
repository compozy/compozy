/**
 * The name of a computer above its place: the machine, the name, the count by state and the model.
 * A computer that does not answer says what is wrong and what helps. It stands upright and keeps
 * its size at every zoom.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet_stage";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, Sparkles, Unplug } from "@compozy/ui/icons";

import { Button, cn, Pill, Spinner, StateGlyph, type StateGlyphState } from "@compozy/ui";

import { troubleOf } from "../chrome/computer-trouble";
import { ComputerIcon } from "../computers/computer-icon";
import { COUNTED, labelScale, moreFinishedSign, restWords } from "../computers/label-box";
import type { Detail, FleetComputer, FleetComputerLink, FleetSessionState } from "../contract";
import type { StateCounts } from "../lib/selectors";
import type { Rect } from "./camera";
import { moreFinishedWords, stateWord } from "./describe";
import type { PlaceLabelSpot } from "./place-label-plan";

/** Amber means one thing on the map: a session needs you. So trouble has a plain mark here. */
function TroubleMark({ link }: { link: FleetComputerLink }) {
  switch (link) {
    case "connecting":
    case "reconnecting":
      return <Spinner aria-hidden="true" className="size-3 shrink-0" />;
    case "offline":
    case "disabled":
      return <Pill.Dot />;
    case "needs_pro":
      return <Pill.Dot tone="brand" />;
    case "online":
    case "failed":
    case "incompatible":
      return <Unplug aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />;
  }
}

const GLYPHS: Readonly<Partial<Record<FleetSessionState, StateGlyphState>>> = {
  needs_you: "attention",
  working: "running",
  failed: "failed",
  waiting: "queued",
  done: "done",
};

function Counts({ counts, locale }: { counts: StateCounts; locale: Locale }) {
  const shown = COUNTED.filter(state => counts[state] > 0);
  if (shown.length === 0) {
    return <span className="text-muted-foreground">{restWords(counts, locale)}</span>;
  }
  return (
    <span className="flex items-center gap-2">
      {shown.map(state => (
        <span className="flex items-center gap-1 text-fg-2 tabular-nums" key={state}>
          <StateGlyph size="sm" state={GLYPHS[state]!} still />
          <span aria-hidden="true">{counts[state]}</span>
          <span className="sr-only">
            {m.fleet_stage_count_by_state(
              { state: stateWord(state, locale), count: counts[state] },
              { locale }
            )}
          </span>
        </span>
      ))}
    </span>
  );
}

/** More finished sessions than the map loads. The list has all of them. */
function MoreFinished({ computer, locale }: { computer: FleetComputer; locale: Locale }) {
  const sign = moreFinishedSign(computer);
  if (!sign) return null;
  return (
    <span className="-ml-0.5 shrink-0 text-muted-foreground tabular-nums">
      <span aria-hidden="true">{sign}</span>
      <span className="sr-only">{moreFinishedWords(computer.moreFinished ?? 0, locale)}</span>
    </span>
  );
}

type FactsProps = Pick<PlaceLabelProps, "computer" | "counts" | "spot"> & { locale: Locale };

/** The state of a computer that does not answer, or the count of its sessions by state. */
function Facts({ computer, counts, spot: { form }, locale }: FactsProps) {
  const trouble = form === "name" ? null : troubleOf(computer, locale);
  if (trouble) {
    return (
      <span className="inline-flex shrink-0 items-center gap-1.5 text-fg-2">
        <TroubleMark link={computer.link} />
        {trouble.status}
      </span>
    );
  }
  if (form !== "full") return null;
  return (
    <>
      <Counts counts={counts} locale={locale} />
      <MoreFinished computer={computer} locale={locale} />
    </>
  );
}

export interface PlaceLabelProps {
  computer: FleetComputer;
  counts: StateCounts;
  detail: Detail;
  /** The floor in world pixels. The label hangs on its top middle. */
  floor: Rect;
  onOpen: () => void;
  onAction: () => void;
  spot: PlaceLabelSpot;
}

export function PlaceLabel({
  computer,
  counts,
  detail,
  floor,
  onOpen,
  onAction,
  spot,
}: PlaceLabelProps) {
  const locale = useLocale();
  const { link, name } = computer;
  const { form, words, stack, rect } = spot;
  const action = form === "name" ? null : troubleOf(computer, locale)?.action;
  const ActionIcon = link === "needs_pro" ? Sparkles : RefreshCw;
  const facts = <Facts computer={computer} counts={counts} locale={locale} spot={spot} />;
  const second = words ? (
    <span className="truncate leading-4 text-muted-foreground">{words}</span>
  ) : null;
  return (
    <div
      className="fv-place-label"
      data-computer={computer.id}
      data-form={form}
      data-fv-chrome=""
      data-stack={stack || undefined}
      style={{
        width: stack ? rect.width : undefined,
        height: rect.height,
        left: floor.x + floor.width / 2,
        top: floor.y,
        ["--fv-dx" as string]: `${spot.dx}px`,
        ["--fv-dy" as string]: `${spot.dy}px`,
      }}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <ComputerIcon computer={computer} dim={link !== "online"} size={labelScale(detail).icon} />
        <div className="flex min-w-0 flex-col">
          <span className="flex min-w-0 items-center gap-2.5">
            <button
              aria-label={m.fleet_stage_show_place({ name }, { locale })}
              className={cn(
                "truncate rounded-sm leading-tight font-semibold text-fg outline-none after:absolute after:inset-0 after:rounded-[inherit] focus-visible:shadow-focus-ring",
                detail === "far" ? "text-compact-h1" : "text-detail-h1"
              )}
              onClick={onOpen}
              style={{ maxWidth: spot.name }}
              type="button"
            >
              {name}
            </button>
            {stack ? null : facts}
          </span>
          {stack ? null : second}
        </div>
        {action ? (
          <Button
            aria-label={m.fleet_stage_place_action({ action, name }, { locale })}
            className="relative z-1 ml-auto"
            onClick={onAction}
            size="xs"
            type="button"
            variant="secondary"
          >
            <ActionIcon aria-hidden="true" data-icon="inline-start" />
            {action}
          </Button>
        ) : null}
      </div>
      {stack ? (
        <div className={cn("flex min-w-0", stack > 1 ? "flex-col" : "items-center gap-2.5")}>
          <span className="flex shrink-0 items-center gap-2.5">{facts}</span>
          {second}
        </div>
      ) : null}
    </div>
  );
}
