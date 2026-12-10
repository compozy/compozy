/**
 * Draft adapter for the production `SessionPanelToggle` named form (`_uiux.md` §S1).
 * Draft fixtures carry Lucide components; production takes an icon token from the command
 * palette icon registry. This maps the component back to its token, so every draft head draws
 * the production toggle. A component the registry does not list reads as `puzzle`, as in
 * production.
 */
import type { LucideIcon } from "@compozy/ui/icons";

import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { cmdPaletteIconRegistry } from "@/systems/os/lib/cmd-palette-icons";

function iconTokenFor(icon: LucideIcon): string {
  return (
    Object.entries(cmdPaletteIconRegistry).find(([, glyph]) => glyph === icon)?.[0] ?? "puzzle"
  );
}

export interface PanelToggleProps {
  icon: LucideIcon;
  name: string;
  count?: number;
  attention?: boolean;
  open: boolean;
  onToggle: () => void;
  shortcut?: string;
  unhealthyReason?: string;
  testId?: string;
}

export function PanelToggle({ icon, ...props }: PanelToggleProps) {
  return <SessionPanelToggle icon={iconTokenFor(icon)} {...props} />;
}
