import { getLocale, type Locale } from "@compozy/i18n";
import { localizeCoreCommand } from "./cmd-palette-core-labels";
import { resolvePaletteAvailability } from "./cmd-palette-availability";
import type { CmdPaletteContextSnapshot } from "./cmd-palette-context";
import type {
  CmdPaletteStructuralCatalog,
  PaletteRegistry,
  ResolvedPaletteCommand,
} from "./cmd-palette-types";
import {
  primaryShortcutModifier,
  shortcutLabel,
  type ShortcutMap,
} from "./window-manager-shortcuts";

export const EMPTY_PALETTE_REGISTRY: PaletteRegistry = {
  commands: [],
  byId: new Map(),
  sources: [],
  catalogRevision: "",
  stale: false,
  daemonReachable: false,
};

export interface PaletteRegistryInput {
  readonly shortcutOverrides?: ShortcutMap | undefined;
  readonly locale?: Locale;
  readonly catalog: CmdPaletteStructuralCatalog | null;
  readonly context: CmdPaletteContextSnapshot | null;
  readonly daemonReachable: boolean;
  readonly stale: boolean;
  /** Platform string used to render ⌘ vs ⌃ in chord badges. */
  readonly platform: string;
  readonly browserTab?: boolean;
  readonly desktopBrowserTab?: boolean;
}

/**
 * Builds the one client registry every surface renders from (`_uiux.md`
 * Component plan): the daemon's structure, judged against this client's
 * context, with the effective chord already formatted.
 *
 * Bindings arrive from the daemon keymap, so no surface can hold a chord
 * literal (BR-6), and because palette rows, menubar items, cheatsheet lines and
 * the settings table all read this object, they cannot disagree about a
 * command's id, label or chord (US-001.AC-4).
 */
export function buildPaletteRegistry({
  catalog,
  shortcutOverrides,
  locale = getLocale(),
  context,
  daemonReachable,
  stale,
  platform,
  browserTab,
  desktopBrowserTab,
}: PaletteRegistryInput): PaletteRegistry {
  if (catalog === null) {
    return { ...EMPTY_PALETTE_REGISTRY, stale, daemonReachable };
  }
  const primaryModifier = primaryShortcutModifier(platform);
  const commands: ResolvedPaletteCommand[] = [];
  const physicalBindings = new Set<string>();
  for (const command of catalog.commands) {
    if (command.id === "browser.annotate" && !browserTab) continue;
    if (command.id === "browser.toggle_devtools" && !desktopBrowserTab) continue;
    const availability = resolvePaletteAvailability(command, context, { daemonReachable }, locale);
    if (!availability.visible) continue;
    // Keep only bindings that belong to this catalog revision and this command.
    const overrides = shortcutOverrides?.[command.id];
    if (overrides) {
      const saved = new Set(overrides);
      for (const chord of command.bindings) {
        if (saved.has(chord)) physicalBindings.add(chord);
      }
    }
    commands.push({
      ...command,
      ...availability,
      ...localizeCoreCommand(command, availability, locale),
      chords: command.bindings.flatMap(binding => {
        const label = shortcutLabel(binding, primaryModifier);
        return label === "" ? [] : [label];
      }),
    });
  }
  const byId = new Map(commands.map(command => [command.id, command]));
  return {
    // The Go menu resolves app.open.browser by ID. The palette has one Open Browser row.
    commands: byId.has("browser.open")
      ? commands.filter(command => command.id !== "app.open.browser")
      : commands,
    byId,
    physicalBindings,
    sources: catalog.sources,
    catalogRevision: catalog.catalogRevision,
    stale,
    daemonReachable,
  };
}
