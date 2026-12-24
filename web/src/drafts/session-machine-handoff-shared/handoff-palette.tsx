/**
 * The command palette over the shell with the focused session's commands, from the production
 * `OsPaletteEntitySections`. The query "continue on" reaches only "Continue on another computer…".
 */
import { useState } from "react";

import { Command, CommandDialog, CommandInput, CommandList } from "@compozy/ui";

import { OsPaletteEntitySections } from "@/systems/os/components/os-palette-entity-sections";
import { OsPaletteFooter } from "@/systems/os/components/os-palette-footer";
import type { OsPaletteEntities } from "@/systems/os/hooks/use-os-palette-entities";
import {
  paletteHeadClass,
  paletteInputRailClass,
  paletteListClass,
} from "@/systems/os/lib/palette-view-inset";

import { HANDOFF_SESSION_ID } from "./handoff-fixtures";

const ENTITIES: OsPaletteEntities = {
  sessions: [],
  sessionTotal: 0,
  messages: [],
  tabs: [],
  tabTotal: 0,
  worktrees: [],
  worktreeTotal: 0,
  selectWorktree: () => undefined,
  moveToComputerSessionId: HANDOFF_SESSION_ID,
};

export function HandoffPalette({
  query = "continue on",
  onMoveToComputer,
}: {
  query?: string;
  onMoveToComputer: () => void;
}) {
  const [open, setOpen] = useState(true);
  return (
    <CommandDialog
      className="sm:max-w-160"
      onOpenChange={setOpen}
      open={open}
      title="Command palette"
    >
      <Command className={paletteInputRailClass} shouldFilter={false}>
        <div className={paletteHeadClass}>
          <CommandInput
            placeholder="Search apps, sessions, and actions…"
            value={query}
            variant="quiet"
          />
        </div>
        <CommandList
          className={`${paletteListClass} **:data-[testid=os-palette-section-session-link]:mt-0 **:data-[testid=os-palette-section-session-link]:border-t-0 **:data-[testid=os-palette-section-session-link]:pt-0`}
        >
          <OsPaletteEntitySections
            destination={false}
            entities={ENTITIES}
            onGoToTab={() => undefined}
            onMoveToComputer={() => {
              setOpen(false);
              onMoveToComputer();
            }}
            onOpenSession={() => undefined}
            onSelectWorktree={() => undefined}
          />
        </CommandList>
        <OsPaletteFooter enterHint="open" />
      </Command>
    </CommandDialog>
  );
}
