import { shell_core_views } from "@compozy/i18n/messages/shell_core";
import * as m from "@compozy/i18n/messages/shell_commands";
import { type Locale, getLocale } from "@compozy/i18n";

// Group names also drive ranking and filtering. Translate them only for display.
export function paletteSectionLabel(group: string, locale: Locale = getLocale()): string {
  switch (group) {
    case "Agents":
      return m.shell_commands_agents({}, { locale });
    case "Apps":
      return m.shell_commands_apps({}, { locale });
    case "Automations":
      return m.shell_commands_automations({}, { locale });
    case "Browser":
      return m.shell_commands_browser({}, { locale });
    case "Cases":
      return m.shell_commands_cases({}, { locale });
    case "Commands":
      return m.shell_commands_commands({}, { locale });
    case "Core areas":
      return m.shell_commands_core_areas({}, { locale });
    case "Dashboard":
      return m.shell_commands_dashboard({}, { locale });
    case "Desktops":
      return m.shell_commands_desktops({}, { locale });
    case "Extensions":
      return m.shell_commands_extensions({}, { locale });
    case "Files":
      return m.shell_commands_files({}, { locale });
    case "Layout":
      return m.shell_commands_layout({}, { locale });
    case "Loops":
      return m.shell_commands_loops({}, { locale });
    case "Marketplace":
      return m.shell_commands_marketplace({}, { locale });
    case "New tab":
      return m.shell_commands_new_tab({}, { locale });
    case "Pinned":
      return m.shell_commands_pinned({}, { locale });
    case "Profiles":
      return m.shell_commands_profiles({}, { locale });
    case "Recents":
      return m.shell_commands_recents({}, { locale });
    case "Sessions":
      return m.shell_commands_sessions({}, { locale });
    case "Session":
      return m.shell_commands_session({}, { locale });
    case "Settings":
      return m.shell_commands_settings({}, { locale });
    case "Shell":
      return m.shell_commands_shell({}, { locale });
    case "Tabs":
      return m.shell_commands_tabs({}, { locale });
    case "Terminal":
      return m.shell_commands_terminal({}, { locale });
    case "Terminals":
      return m.shell_commands_terminals({}, { locale });
    case "Tiling":
      return m.shell_commands_tiling({}, { locale });
    case "Usage":
      return m.shell_commands_usage({}, { locale });
    case "Vault":
      return m.shell_commands_vault({}, { locale });
    case "Views":
      return shell_core_views({}, { locale });
    case "Window":
      return m.shell_commands_window({}, { locale });
    case "Workspaces":
      return m.shell_commands_workspaces({}, { locale });
    case "Worktrees":
      return m.shell_commands_worktrees({}, { locale });
    default:
      return group;
  }
}
