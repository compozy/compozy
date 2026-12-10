import { Puzzle, type LucideIcon } from "@compozy/ui/icons";

// Deep import: the icon registry is a leaf module, and the systems/os barrel reaches this
// system through the session window, so a barrel edge here would close a cycle.
import { cmdPaletteIconRegistry } from "@/systems/os/lib/cmd-palette-icons";

/** A panel icon token from the manifest; a token the registry does not list reads as `puzzle`. */
export function panelIcon(token: string): LucideIcon {
  return cmdPaletteIconRegistry[token] ?? Puzzle;
}
