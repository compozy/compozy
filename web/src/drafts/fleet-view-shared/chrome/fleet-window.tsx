/** The Sessions window with its three views. The map covers every project and computer. */
import { protoHref } from "@protohq/cli";
import { List, Map, MessagesSquare, SquareKanban } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { ToggleGroup, ToggleGroupItem, useTopbarSlot, type TopbarSlotValue } from "@compozy/ui";

import { OsWindowSurface } from "@/systems/os/components/os-window-surface";

const LIST = { slug: "sessions-by-computer", state: "list-separate-project" };
const KANBAN = { slug: "sessions-by-computer-kanban", state: "kanban-bands-projects" };

const open = ({ slug, state }: typeof LIST) => window.location.assign(protoHref(slug, state));

/** `SessionViewToggle` with the third view. The two others open their own prototypes. */
export function FleetViewToggle({ iconsOnly }: { iconsOnly: boolean }) {
  const item = (label: string) => (iconsOnly ? <span className="sr-only">{label}</span> : label);
  return (
    <ToggleGroup
      aria-label="View"
      multiple={false}
      onValueChange={next => {
        if (next[0] === "list") open(LIST);
        if (next[0] === "kanban") open(KANBAN);
      }}
      size="sm"
      value={["map"]}
    >
      <ToggleGroupItem value="list">
        <List aria-hidden="true" data-icon="inline-start" />
        {item("List")}
      </ToggleGroupItem>
      <ToggleGroupItem value="kanban">
        <SquareKanban aria-hidden="true" data-icon="inline-start" />
        {item("Kanban")}
      </ToggleGroupItem>
      <ToggleGroupItem value="map">
        <Map aria-hidden="true" data-icon="inline-start" />
        {item("Map")}
      </ToggleGroupItem>
    </ToggleGroup>
  );
}

function Publish({ value }: { value: TopbarSlotValue }) {
  useTopbarSlot(value);
  return null;
}

export interface FleetWindowProps {
  /** A tab that is too narrow for words beside the icons. */
  narrow: boolean;
  actions: ReactNode;
  className?: string;
  children: ReactNode;
}

export function FleetWindow({ narrow, actions, className, children }: FleetWindowProps) {
  return (
    <OsWindowSurface
      className={className}
      glyph={<MessagesSquare />}
      onClose={() => undefined}
      title="Sessions"
    >
      <Publish value={{ overflow: <FleetViewToggle iconsOnly={narrow} />, actions }} />
      <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden">{children}</div>
    </OsWindowSurface>
  );
}
