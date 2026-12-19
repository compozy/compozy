import * as m from "@compozy/i18n/messages/shell_commands";
/**
 * Shortcut IDs the window manager retired with tabs and splits. A stored
 * binding to one still loads and does nothing (US-018.EC-1); the daemon skips
 * them (`internal/windowmanager/retired_shortcuts.go`) but its settings payload
 * does not say which IDs are retired, so the web keeps this one list to resolve
 * and mark them. Remove in v0.8.0, together with the daemon's acceptance of these IDs.
 */
const RETIRED_SHORTCUT_TITLES: Readonly<Record<string, string>> = {
  get "window.minimize"() {
    return m.shell_commands_minimize_window();
  },
  get "window.zoom"() {
    return m.shell_commands_zoom_window();
  },
  get "window.toggle_floating"() {
    return m.shell_commands_float_window();
  },
  get "window.tile.top-left"() {
    return m.shell_commands_tile_to_top_left();
  },
  get "window.tile.top-right"() {
    return m.shell_commands_tile_to_top_right();
  },
  get "window.tile.bottom-left"() {
    return m.shell_commands_tile_to_bottom_left();
  },
  get "window.tile.bottom-right"() {
    return m.shell_commands_tile_to_bottom_right();
  },
  get "window.merge_all"() {
    return m.shell_commands_merge_all_windows();
  },
  get "window.tab.detach"() {
    return m.shell_commands_detach_tab();
  },
};

export function isRetiredShortcutId(commandId: string): boolean {
  return Object.hasOwn(RETIRED_SHORTCUT_TITLES, commandId);
}

/** The name the action had before it was retired, so the row reads as what the person bound. */
export function retiredShortcutTitle(commandId: string): string {
  return RETIRED_SHORTCUT_TITLES[commandId] ?? commandId;
}

/**
 * The map without its retired entries. The daemon skips a retired binding, so
 * its chord is free: it must not block or shadow a live action in any conflict
 * check, even while the row stays listed for removal.
 */
export function withoutRetiredShortcuts<T>(map: Readonly<Record<string, T>>): Record<string, T> {
  return Object.fromEntries(Object.entries(map).filter(([id]) => !isRetiredShortcutId(id)));
}
