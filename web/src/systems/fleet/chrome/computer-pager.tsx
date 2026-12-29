/** On a phone the map shows one computer. The owner steps through them here. */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { ChevronLeft, ChevronRight } from "@compozy/ui/icons";

import { Button, StateGlyph, cn } from "@compozy/ui";

import { ComputerIcon } from "../computers/computer-icon";
import type { FleetSnapshot } from "../contract";
import { stateCounts } from "../lib/selectors";
import { troubleOf } from "./computer-trouble";
import { PLATE } from "./plate";

const ICON = 24;

export interface ComputerPagerProps {
  snapshot: FleetSnapshot;
  index: number;
  onChange: (index: number) => void;
}

export function ComputerPager({ snapshot, index, onChange }: ComputerPagerProps) {
  const locale = useLocale();
  const { computers } = snapshot;
  // A computer can leave while the pager stands on the last one.
  const at = Math.min(index, computers.length - 1);
  const computer = computers[at];
  if (!computer || computers.length < 2) return null;
  const asks = stateCounts(snapshot, computer.id).needs_you > 0;
  const trouble = troubleOf(computer, locale);
  const format = new Intl.NumberFormat(locale);
  const step = (by: number) => onChange((at + by + computers.length) % computers.length);
  return (
    <nav
      aria-label={m.fleet_computers({}, { locale })}
      className={cn(PLATE, "flex min-w-0 items-center p-1")}
      data-fv-chrome=""
      data-testid="fleet-computer-pager"
    >
      <Button
        aria-label={m.fleet_previous_computer({}, { locale })}
        onClick={() => step(-1)}
        size="icon-lg"
        type="button"
        variant="quiet"
      >
        <ChevronLeft aria-hidden="true" />
      </Button>
      <span aria-live="polite" className="flex w-44 min-w-0 items-center justify-center gap-2">
        {asks ? <StateGlyph size="sm" state="attention" still /> : null}
        <ComputerIcon device={computer.device} dim={computer.link !== "online"} size={ICON} />
        <span className="truncate text-body font-medium text-fg">{computer.name}</span>
        {trouble ? <span className="sr-only">{trouble.status}</span> : null}
        <span className="shrink-0 text-meta text-muted-foreground tabular-nums">
          {`${format.format(at + 1)}/${format.format(computers.length)}`}
        </span>
      </span>
      <Button
        aria-label={m.fleet_next_computer({}, { locale })}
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
