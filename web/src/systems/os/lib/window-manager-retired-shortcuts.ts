import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
/** Saved bindings for these IDs have no action. Keep their labels so Settings can remove them. */
const RETIRED_SHORTCUT_TITLES = (locale: Locale): Readonly<Record<string, string>> => ({
  get "window.minimize"() {
    return m.shell_commands_minimize_window({}, { locale });
  },
  get "window.zoom"() {
    return m.shell_commands_zoom_window({}, { locale });
  },
  get "window.toggle_floating"() {
    return m.shell_commands_float_window({}, { locale });
  },
  get "window.tile.top-left"() {
    return m.shell_commands_tile_to_top_left({}, { locale });
  },
  get "window.tile.top-right"() {
    return m.shell_commands_tile_to_top_right({}, { locale });
  },
  get "window.tile.bottom-left"() {
    return m.shell_commands_tile_to_bottom_left({}, { locale });
  },
  get "window.tile.bottom-right"() {
    return m.shell_commands_tile_to_bottom_right({}, { locale });
  },
  get "window.merge_all"() {
    return m.shell_commands_merge_all_windows({}, { locale });
  },
  get "window.tab.detach"() {
    return m.shell_commands_detach_tab({}, { locale });
  },
});

export function isRetiredShortcutId(commandId: string, locale: Locale = getLocale()): boolean {
  return Object.hasOwn(RETIRED_SHORTCUT_TITLES(locale), commandId);
}

/** The name the action had before it was retired, so the row reads as what the person bound. */
export function retiredShortcutTitle(commandId: string, locale: Locale = getLocale()): string {
  return RETIRED_SHORTCUT_TITLES(locale)[commandId] ?? commandId;
}

/**
 * The map without its retired entries. The daemon skips a retired binding, so
 * its chord is free: it must not block or shadow a live action in any conflict
 * check, even while the row stays listed for removal.
 */
export function withoutRetiredShortcuts<T>(
  map: Readonly<Record<string, T>>,
  locale: Locale = getLocale()
): Record<string, T> {
  return Object.fromEntries(Object.entries(map).filter(([id]) => !isRetiredShortcutId(id, locale)));
}
