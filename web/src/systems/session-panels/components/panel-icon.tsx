import { Puzzle, type LucideProps } from "@compozy/ui/icons";

// Deep import: the icon registry is a leaf module, and the systems/os barrel reaches this
// system through the session window, so a barrel edge here would close a cycle.
import { cmdPaletteIconRegistry } from "@/systems/os/lib/cmd-palette-icons";

/** A panel's manifest icon token as a glyph; a token the registry does not list draws `puzzle`. */
export function PanelIcon({ token, ...props }: LucideProps & { token: string }) {
  const Glyph = cmdPaletteIconRegistry[token];
  if (Glyph) return <Glyph {...props} />;
  return <Puzzle {...props} />;
}
