/** On a phone the map shows one computer. The owner steps through them here. */
import { ChevronLeft, ChevronRight } from "@compozy/ui/icons";

import { Button, StateGlyph } from "@compozy/ui";

import { ComputerIcon } from "../computers/computer-icon";
import type { FleetSnapshot } from "../contract";
import { stateCounts } from "../data/selectors";

const ICON = 24;

export interface ComputerPagerProps {
  snapshot: FleetSnapshot;
  index: number;
  onChange: (index: number) => void;
}

export function ComputerPager({ snapshot, index, onChange }: ComputerPagerProps) {
  const { computers } = snapshot;
  const computer = computers[index];
  if (!computer || computers.length < 2) return null;
  const asks = stateCounts(snapshot, computer.id).needs_you;
  const step = (by: number) => onChange((index + by + computers.length) % computers.length);
  return (
    <nav
      aria-label="Computers"
      className="flex min-w-0 items-center rounded-lg bg-elevated p-1 shadow-[0_1px_4px_rgb(0_0_0/0.25)]"
      data-fv-chrome=""
      data-testid="fleet-computer-pager"
    >
      <Button
        aria-label="Previous computer"
        onClick={() => step(-1)}
        size="icon-lg"
        type="button"
        variant="quiet"
      >
        <ChevronLeft aria-hidden="true" />
      </Button>
      <span aria-live="polite" className="flex w-44 min-w-0 items-center justify-center gap-2">
        {asks > 0 ? <StateGlyph size="sm" state="attention" still /> : null}
        <ComputerIcon device={computer.device} dim={computer.link !== "online"} size={ICON} />
        <span className="truncate text-body font-medium text-fg">{computer.name}</span>
        <span className="shrink-0 text-meta text-muted-foreground tabular-nums">
          {`${index + 1}/${computers.length}`}
        </span>
      </span>
      <Button
        aria-label="Next computer"
        onClick={() => step(1)}
        size="icon-lg"
        type="button"
        variant="quiet"
      >
        <ChevronRight aria-hidden="true" />
      </Button>
    </nav>
  );
}
