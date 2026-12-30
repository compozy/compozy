/** The name under a character. It keeps one size on the screen at every zoom. */
import { KindIcon, StateGlyph, cn, providerKindIconRegistry } from "@compozy/ui";

import type { Detail } from "../contract";
import type { NameSpot } from "./name-plan";
import { logoOf, secondLine, type SceneSeat } from "./scene";
import { stateMark } from "./state-mark";
import { TeamCounts } from "./team-counts-line";

export interface NameTagProps {
  seat: SceneSeat;
  detail: Detail;
  selected: boolean;
  spot: NameSpot;
  /** The seat under the pointer. Its name lies over the others. */
  over?: boolean;
}

export function NameTag({ seat, detail, selected, spot, over }: NameTagProps) {
  const glyph = stateMark(seat);
  const logo = spot.logo ? logoOf(seat) : null;
  const second = secondLine(seat, detail, over);
  const { counts } = seat;
  return (
    <div
      aria-hidden="true"
      className={cn("fv-name", seat.seat.kind === "leader" && "fv-name-leader")}
      data-over={over || undefined}
      data-root={seat.rootId}
      data-seat={seat.id}
      data-selected={selected || undefined}
      data-state={seat.session.state}
      style={{
        left: seat.ground.x,
        top: seat.nameTop,
        maxWidth: spot.width,
        ["--fv-dx" as string]: `${spot.dx}px`,
        ["--fv-dy" as string]: `${spot.dy}px`,
      }}
    >
      <span className="flex max-w-full min-w-0 items-center gap-1.5">
        {glyph ? <StateGlyph className="shrink-0" size="sm" state={glyph} still /> : null}
        {logo ? (
          <KindIcon
            className="shrink-0"
            kind={logo}
            registry={providerKindIconRegistry}
            size="xs"
            tone="default"
          />
        ) : null}
        <span className="min-w-0 truncate">{seat.name}</span>
      </span>
      {second ? (
        <span className="max-w-full min-w-0 truncate text-muted-foreground">{second}</span>
      ) : null}
      {counts ? <TeamCounts counts={counts} /> : null}
    </div>
  );
}
