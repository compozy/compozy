import type { ReactNode } from "react";

import { MenubarItem, MenubarShortcut } from "@compozy/ui";

import { usePaletteCommand } from "../../hooks/use-palette-registry";

export interface MenubarCommandItemProps {
  /** Registry command id; the menu curates order, the registry defines the item. */
  commandId: string;
  /** Decorative navigation glyph. The registry supplies the entire accessible label. */
  icon?: ReactNode;
  /** Visible group description when all of its commands share the same disabled reason. */
  sharedReasonId?: string;
  /** Runs the command through the one dispatch seam. */
  onRun: (commandId: string) => void;
}

/**
 * A menubar item projected from the registry (BR-17, `_uiux.md` S11).
 *
 * Menus curate grouping and order and nothing else: label, chord, availability
 * and reason all come from the same projection the palette renders, so the two
 * cannot drift and US-001.AC-4 holds by construction. There is deliberately no
 * label override — a menu-local string would be exactly the second source of
 * truth this task deletes. An item whose command becomes unavailable disables
 * in place with the runtime's reason; it never vanishes mid-session
 * (US-035.EC-1).
 */
export function MenubarCommandItem({
  commandId,
  icon,
  onRun,
  sharedReasonId,
}: MenubarCommandItemProps) {
  const command = usePaletteCommand(commandId);
  if (command === null) return null;
  return (
    <MenubarItem
      aria-describedby={sharedReasonId}
      className={
        command.reason ? "data-disabled:text-muted-foreground data-disabled:opacity-100" : undefined
      }
      data-testid={`os-menubar-command-${commandId}`}
      disabled={!command.available}
      onClick={() => onRun(commandId)}
    >
      {icon}
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span className="block">{command.title}</span>
        {!command.available && command.reason && !sharedReasonId ? (
          <span className="mt-0.5 block text-meta text-subtle">{command.reason}</span>
        ) : null}
      </span>
      {command.chords.length > 0 ? <MenubarShortcut>{command.chords[0]}</MenubarShortcut> : null}
    </MenubarItem>
  );
}
