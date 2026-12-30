/** The second line under the name of a team leader: its sessions by state. */
import { StateGlyph } from "@compozy/ui";

import type { StateCounts } from "../lib/selectors";
import { teamCounts } from "./team-counts";

export function TeamCounts({ counts }: { counts: StateCounts }) {
  return (
    <span className="flex items-center gap-2 font-medium text-fg-2 tabular-nums">
      {teamCounts(counts).map(({ state, glyph, count }) => (
        <span className="flex items-center gap-1" key={state}>
          <StateGlyph className="shrink-0" size="sm" state={glyph} still />
          {count}
        </span>
      ))}
    </span>
  );
}
