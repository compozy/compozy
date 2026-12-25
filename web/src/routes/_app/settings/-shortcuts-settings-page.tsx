import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import type { WindowManagerSettingsSection } from "@/systems/os";
import {
  SettingsGroup,
  SettingsLiveChip,
  SettingsPageFrame,
  SettingsPageState,
  useSettingsTopbar,
  useShortcutsSettingsData,
  useWindowManagerKeyboardEditors,
  WindowManagerGlobalHotkeys,
  WindowManagerShortcutTable,
} from "@/systems/settings";

/**
 * The loaded page. Keyboard state is daemon-owned and applies live, so the
 * table, aliases and global hotkeys write through their own path and the page
 * has no save bar (US-022.AC-3).
 */
function ShortcutsSettingsView({
  clientId,
  focusCommandId,
  meta,
  section,
  workspaceId,
}: {
  clientId: string | undefined;
  focusCommandId?: string;
  meta: ReadonlyArray<{ key: string; content: ReactNode }>;
  section: WindowManagerSettingsSection;
  workspaceId: string;
}) {
  const locale = useLocale();

  const { aliases, globalRecorder, recorder, bindingApply } = useWindowManagerKeyboardEditors(
    section,
    workspaceId,
    clientId
  );

  return (
    <SettingsPageFrame
      description={m.web_routes_changes_apply_as_you_make_them({}, { locale })}
      meta={meta}
      slug="shortcuts"
      width="wide"
    >
      <SettingsGroup
        action={<SettingsLiveChip />}
        bare
        help={m.web_routes_click_a_shortcut_to_change_it_only_the({}, { locale })}
        title={m.web_routes_shortcuts({}, { locale })}
      >
        <div className="overflow-hidden rounded-lg bg-card shadow-card">
          <WindowManagerShortcutTable
            aliases={aliases}
            apply={bindingApply}
            focusCommandId={focusCommandId}
            recorder={recorder}
            section={section}
          />
          <WindowManagerGlobalHotkeys recorder={globalRecorder} section={section} />
        </div>
      </SettingsGroup>
    </SettingsPageFrame>
  );
}

/** Every keyboard shortcut, its aliases, and the global hotkeys for the active workspace. */
export function ShortcutsSettingsPage({ focusCommandId }: { focusCommandId?: string }) {
  const locale = useLocale();

  useSettingsTopbar();
  const data = useShortcutsSettingsData();

  if (data.isPending) return <SettingsPageState slug="shortcuts" state="loading" />;
  if (data.error !== null) {
    return (
      <SettingsPageState error={data.error} onRetry={data.retry} slug="shortcuts" state="error" />
    );
  }
  if (data.keyboard === null) return <SettingsPageState slug="shortcuts" state="loading" />;

  const meta = [
    data.workspaceName ? { key: "workspace", content: <span>{data.workspaceName}</span> } : null,
    data.keyboard.scope === "workspace"
      ? {
          key: "scope",
          content: <span>{m.web_routes_saved_for_this_project({}, { locale })}</span>,
        }
      : null,
  ].filter((entry): entry is NonNullable<typeof entry> => entry !== null);

  return (
    <ShortcutsSettingsView
      clientId={data.clientId}
      focusCommandId={focusCommandId}
      meta={meta}
      section={data.keyboard}
      workspaceId={data.workspaceId}
    />
  );
}
