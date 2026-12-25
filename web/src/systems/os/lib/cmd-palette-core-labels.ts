import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_core";

import { findSettingsSection } from "@/systems/settings/lib/sections";

import type { CmdPaletteStructuralCommand, CmdPaletteAvailability } from "./cmd-palette-types";

// IDs belong to internal/cmdpalette/corecmds. Keep the cached catalog in its original language.
const titles = new Map([
  ["processes.left_running", m.shell_core_processes_left_running],
  ["palette.open", m.shell_core_palette_open],
  ["palette.summon.global", m.shell_core_palette_summon_global],
  ["session.new", m.shell_core_session_new],
  ["scope.global.toggle", m.shell_core_scope_global_toggle],
  ["window.nav.back", m.shell_core_window_nav_back],
  ["sidebar.toggle", m.shell_core_sidebar_toggle],
  ["shell.sessions.toggle", m.shell_core_shell_sessions_toggle],
  ["shortcuts.cheatsheet", m.shell_core_shortcuts_cheatsheet],
  ["window.close", m.shell_core_window_close],
  ["window.focus.left", m.shell_core_window_focus_left],
  ["window.focus.right", m.shell_core_window_focus_right],
  ["window.focus.up", m.shell_core_window_focus_up],
  ["window.focus.down", m.shell_core_window_focus_down],
  ["window.focus.last", m.shell_core_window_focus_last],
  ["window.split.right", m.shell_core_window_split_right],
  ["window.split.down", m.shell_core_window_split_down],
  ["window.tab.new", m.shell_core_window_tab_new],
  ["window.tab.next", m.shell_core_window_tab_next],
  ["window.tab.previous", m.shell_core_window_tab_previous],
  ["window.tab.last", m.shell_core_window_tab_last],
  ["window.tab.reopen", m.shell_core_window_tab_reopen],
  ["session.cycle.previous", m.shell_core_session_cycle_previous],
  ["session.cycle.next", m.shell_core_session_cycle_next],
  ["session.side.toggle", m.shell_core_session_side_toggle],
  ["session.panel.toggle", m.shell_core_session_panel_toggle],
  ["session.terminal.toggle", m.shell_core_session_terminal_toggle],
  ["session.focus.attention", m.shell_core_session_focus_attention],
  ["desktop.switch.previous", m.shell_core_desktop_switch_previous],
  ["desktop.switch.next", m.shell_core_desktop_switch_next],
  ["desktop.create", m.shell_core_desktop_create],
  ["desktop.overview", m.shell_core_desktop_overview],
  ["workspace.picker", m.shell_core_workspace_picker],
  ["workspace.cycle.previous", m.shell_core_workspace_cycle_previous],
  ["workspace.cycle.next", m.shell_core_workspace_cycle_next],
  ["layout.arrange.two-up", m.shell_core_layout_arrange_two_up],
  ["layout.arrange.main-stack", m.shell_core_layout_arrange_main_stack],
  ["layout.arrange.columns", m.shell_core_layout_arrange_columns],
  ["layout.arrange.grid", m.shell_core_layout_arrange_grid],
  ["layout.balance", m.shell_core_layout_balance],
  ["layout.undo", m.shell_core_layout_undo],
  ["layout.redo", m.shell_core_layout_redo],
  ["window.unsplit", m.shell_core_window_unsplit],
  ["window.tab.move_left", m.shell_core_window_tab_move_left],
  ["window.tab.move_right", m.shell_core_window_tab_move_right],
  ["desktop.update", m.shell_core_desktop_update],
  ["desktop.reorder", m.shell_core_desktop_reorder],
  ["desktop.switch", m.shell_core_desktop_switch],
  ["desktop.delete", m.shell_core_desktop_delete],
  ["window.open", m.shell_core_window_open],
  ["window.navigate", m.shell_core_window_navigate],
  ["window.focus", m.shell_core_window_focus],
  ["window.move", m.shell_core_window_move],
  ["window.swap", m.shell_core_window_swap],
  ["window.tab.activate", m.shell_core_window_tab_activate],
  ["window.tab.reorder", m.shell_core_window_tab_reorder],
  ["window.pin", m.shell_core_window_pin],
  ["window.reopen", m.shell_core_window_reopen],
  ["layout.arrange", m.shell_core_layout_arrange],
  ["layout.resize", m.shell_core_layout_resize],
  ["layout.replace", m.shell_core_layout_replace],
  ["window.tile.left", m.shell_core_window_tile_left],
  ["window.tile.right", m.shell_core_window_tile_right],
  ["window.tile.top", m.shell_core_window_tile_top],
  ["window.tile.bottom", m.shell_core_window_tile_bottom],
  ["window.swap.left", m.shell_core_window_swap_left],
  ["window.swap.right", m.shell_core_window_swap_right],
  ["window.swap.up", m.shell_core_window_swap_up],
  ["window.swap.down", m.shell_core_window_swap_down],
  ["app.open.dashboard", m.shell_core_app_open_dashboard],
  ["app.open.session", m.shell_core_app_open_session],
  ["app.open.browser", m.shell_core_app_open_browser],
  ["app.open.terminal", m.shell_core_app_open_terminal],
  ["app.open.files", m.shell_core_app_open_files],
  ["app.open.new-tab", m.shell_core_app_open_new_tab],
  ["app.open.usage", m.shell_core_app_open_usage],
  ["app.open.settings", m.shell_core_app_open_settings],
  ["app.open.agents", m.shell_core_app_open_agents],
  ["app.open.loops", m.shell_core_app_open_loops],
  ["app.open.automations", m.shell_core_app_open_automations],
  ["app.open.marketplace", m.shell_core_app_open_marketplace],
  ["app.open.vault", m.shell_core_app_open_vault],
  ["palette.view.sessions", m.shell_core_palette_view_sessions],
  ["palette.view.worktrees", m.shell_core_palette_view_worktrees],
  ["palette.view.extensions", m.shell_core_palette_view_extensions],
  ["palette.view.profiles", m.shell_core_palette_view_profiles],
  ["palette.view.agents", m.shell_core_palette_view_agents],
  ["palette.view.loops", m.shell_core_palette_view_loops],
  ["palette.view.automations", m.shell_core_palette_view_automations],
  ["palette.view.marketplace", m.shell_core_palette_view_marketplace],
  ["palette.view.vault", m.shell_core_palette_view_vault],
  ["profile.create", m.shell_core_profile_create],
  ["profile.update", m.shell_core_profile_update],
  ["profile.rename", m.shell_core_profile_rename],
  ["profile.archive", m.shell_core_profile_archive],
  ["profile.unarchive", m.shell_core_profile_unarchive],
  ["profile.use", m.shell_core_profile_use],
  ["profile.delete", m.shell_core_profile_delete],
  ["browser.open", m.shell_core_browser_open],
  ["browser.new_tab", m.shell_core_browser_new_tab],
  ["browser.journal", m.shell_core_browser_journal],
  ["browser.annotate", m.shell_core_browser_annotate],
  ["browser.toggle_devtools", m.shell_core_browser_toggle_devtools],
  ["browser.clear_profile", m.shell_core_browser_clear_profile],
  ["settings.general", m.shell_core_settings_general],
  ["settings.appearance", m.shell_core_settings_appearance],
  ["settings.labels", m.shell_core_settings_labels],
  ["settings.profiles", m.shell_core_settings_profiles],
  ["settings.layouts", m.shell_core_settings_layouts],
  ["settings.shortcuts", m.shell_core_settings_shortcuts],
  ["settings.providers", m.shell_core_settings_providers],
  ["settings.roles", m.shell_core_settings_roles],
  ["settings.skills", m.shell_core_settings_skills],
  ["settings.automation", m.shell_core_settings_automation],
  ["settings.computers", m.shell_core_settings_computers],
  ["settings.attention", m.shell_core_settings_attention],
  ["settings.observability", m.shell_core_settings_observability],
  ["settings.hooks", m.shell_core_settings_hooks],
  ["settings.palette", m.shell_core_settings_palette],
  ["settings.extensions", m.shell_core_settings_extensions],
  ["automation.create.schedule", m.shell_core_automation_create_schedule],
  ["automation.create.event", m.shell_core_automation_create_event],
  ["cases.open", m.shell_core_cases_open],
  ["cases.quiet_heartbeats", m.shell_core_cases_quiet_heartbeats],
]);

const keywords = new Map([
  ["app.open.automations", m.shell_core_automation_terms],
  ["palette.view.automations", m.shell_core_automation_terms],
  ["automation.create.schedule", m.shell_core_schedule_terms],
  ["automation.create.event", m.shell_core_event_terms],
  ["cases.open", m.shell_core_case_terms],
  ["cases.quiet_heartbeats", m.shell_core_quiet_terms],
  ["profile.use", m.shell_core_profile_terms],
  ["app.open.session", m.shell_core_session_terms],
  ["app.open.browser", m.shell_core_browser_terms],
  ["app.open.terminal", m.shell_core_terminal_terms],
  ["app.open.files", m.shell_core_file_terms],
  ["app.open.usage", m.shell_core_usage_terms],
]);

const slotTitles = new Map([
  ["window.tab.jump", m.shell_core_jump_slot],
  ["desktop.switch", m.shell_core_switch_slot],
  ["window.move_to_desktop", m.shell_core_move_slot],
]);

const placeholders = new Map([
  ["Profile name", m.shell_core_profile_name],
  ["Current profile name", m.shell_core_profile_current_name],
  ["New profile name", m.shell_core_profile_new_name],
]);

const reasons = new Map([
  ["needs two windows on this desktop", m.shell_core_needs_windows],
  ["needs a window in a split", m.shell_core_needs_split],
  ["requires an attached shell", m.shell_core_needs_shell],
]);

function commandTitle(id: string, locale: Locale) {
  const fixed = titles.get(id);
  if (fixed) return fixed({}, { locale });
  const delimiter = id.lastIndexOf(".");
  const format = slotTitles.get(id.slice(0, delimiter));
  const slot = id.slice(delimiter + 1);
  if (format && /^[1-9]$/.test(slot)) return format({ slot }, { locale });
  return undefined;
}

function searchTerms(id: string, locale: Locale) {
  if (id.startsWith("settings.")) {
    return findSettingsSection(id.slice("settings.".length), locale)?.keywords;
  }
  return keywords.get(id)?.({}, { locale });
}

function profileFields(command: CmdPaletteStructuralCommand, locale: Locale) {
  const confirmation = command.confirmation;
  return {
    arguments: command.arguments.map(field => {
      const placeholder = field.placeholder && placeholders.get(field.placeholder);
      return placeholder ? { ...field, placeholder: placeholder({}, { locale }) } : field;
    }),
    ...(confirmation && command.id === "profile.delete"
      ? {
          confirmation: {
            ...confirmation,
            title: m.shell_core_delete_title({}, { locale }),
            body: m.shell_core_delete_body({}, { locale }),
            confirm: m.shell_core_delete_action({}, { locale }),
          },
        }
      : {}),
  };
}

/** The runtime's fixed reasons in the language of the user. Extension reasons stay verbatim. */
export function localizedCommandReason(reason: string, locale: Locale) {
  return reasons.get(reason)?.({}, { locale }) ?? reason;
}

// Keep extension labels, user aliases, invocation fields and ranking groups intact.
export function localizeCoreCommand(
  command: CmdPaletteStructuralCommand,
  availability: CmdPaletteAvailability,
  locale: Locale
) {
  if (locale === "en" || command.source !== "core") return;
  const title = commandTitle(command.id, locale);
  if (!title) return;
  const terms = searchTerms(command.id, locale);
  return {
    title,
    keywords: [...(command.keywords ?? []), command.title, ...(terms ? [terms] : [])],
    reason: localizedCommandReason(availability.reason, locale),
    ...(command.id.startsWith("profile.") ? profileFields(command, locale) : {}),
  };
}
