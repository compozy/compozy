/**
 * The name of a computer above its place: the machine, the name, the count by state and the model.
 * A computer that does not answer says what is wrong and what helps. It stands upright and keeps
 * its size at every zoom. The status words are the ones of the Computers page.
 */
import { RefreshCw, Sparkles, Unplug } from "@compozy/ui/icons";

import { Button, cn, StateGlyph, type StateGlyphState } from "@compozy/ui";

import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";
import type { ComputerStatus } from "@/systems/computers/lib/remote-computers-types";

import { ComputerIcon } from "../computers/computer-icon";
import {
  COUNTED,
  labelScale,
  LINK_ACTION,
  LINK_WORDS,
  NAME_MAX,
  secondWords,
} from "../computers/label-box";
import type { Detail, FleetComputer, FleetComputerLink, FleetSessionState } from "../contract";
import type { StateCounts } from "../data/selectors";
import type { Rect } from "./camera";
import type { PlaceLabelSpot } from "./place-label-plan";

const STATUS: Readonly<Partial<Record<FleetComputerLink, ComputerStatus>>> = {
  connecting: "connecting",
  reconnecting: "connecting",
  offline: "offline",
  needs_pro: "needs_pro",
};

/** Amber means one thing on the map: a session needs you. So trouble has a plain mark here. */
function Status({ link }: { link: Exclude<FleetComputerLink, "online"> }) {
  const status = STATUS[link];
  if (status) return <ComputerStatusChip status={status} />;
  return (
    <span className="inline-flex items-center gap-1.5 text-fg-2">
      <Unplug aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
      {LINK_WORDS[link]}
    </span>
  );
}

const GLYPHS: Readonly<Partial<Record<FleetSessionState, StateGlyphState>>> = {
  needs_you: "attention",
  working: "running",
  failed: "failed",
  waiting: "queued",
  done: "done",
};

function Counts({ counts }: { counts: StateCounts }) {
  const shown = COUNTED.filter(state => counts[state] > 0);
  if (shown.length === 0) {
    return (
      <span className="text-muted-foreground">{counts.total > 0 ? "At rest" : "No sessions"}</span>
    );
  }
  return (
    <span className="flex items-center gap-2">
      {shown.map(state => (
        <span className="flex items-center gap-1 text-fg-2 tabular-nums" key={state}>
          <StateGlyph size="sm" state={GLYPHS[state]!} still />
          {counts[state]}
        </span>
      ))}
    </span>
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
  const { device, link, name } = computer;
  const { form } = spot;
  const { icon, height } = labelScale(detail);
  const words = secondWords(computer, form);
  const action = form === "name" ? undefined : LINK_ACTION[link];
  const ActionIcon = link === "needs_pro" ? Sparkles : RefreshCw;
  return (
    <div
      aria-label={name}
      className="fv-place-label"
      data-computer={computer.id}
      data-form={form}
      data-fv-chrome=""
      role="group"
      style={{
        height,
        left: floor.x + floor.width / 2,
        top: floor.y,
        ["--fv-dx" as string]: `${spot.dx}px`,
        ["--fv-dy" as string]: `${spot.dy}px`,
      }}
    >
      <ComputerIcon device={device} dim={link !== "online"} size={icon} />
      <div className="flex min-w-0 flex-col">
        <span className="flex min-w-0 items-center gap-2.5">
          <button
            aria-label={`Show ${name}`}
            className={cn(
              "truncate rounded-sm leading-tight font-semibold text-fg outline-none after:absolute after:inset-0 after:rounded-[inherit] focus-visible:shadow-focus-ring",
              detail === "far" ? "text-compact-h1" : "text-detail-h1"
            )}
            onClick={onOpen}
            style={{ maxWidth: NAME_MAX }}
            type="button"
          >
            {name}
          </button>
          {link === "online" && form === "full" ? <Counts counts={counts} /> : null}
          {link !== "online" && form !== "name" ? <Status link={link} /> : null}
        </span>
        {words ? <span className="truncate leading-4 text-muted-foreground">{words}</span> : null}
      </div>
      {action ? (
        <Button
          aria-label={`${action} ${name}`}
          className="relative z-1"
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
  );
}
