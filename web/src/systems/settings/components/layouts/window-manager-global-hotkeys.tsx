import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, ExternalLink, Globe2 } from "@compozy/ui/icons";
import { useId } from "react";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import {
  isDesktopShell,
  ShortcutBindingKeys,
  type WindowManagerSettingsSection,
} from "@/systems/os";

import type { GlobalShortcutRecorderModel } from "../../hooks/use-global-shortcut-recorder";
import { WindowManagerBindingConflict } from "./window-manager-binding-conflict";

type GlobalRegistration = WindowManagerSettingsSection["globalShortcuts"][number];

function statusText(
  shell: boolean,
  status: GlobalRegistration["status"],
  locale: Locale = getLocale()
): string {
  if (!shell) return m.settings_layout_desktop_only({}, { locale });
  switch (status) {
    case "pending":
      return m.settings_layout_global_hotkey_checking({}, { locale });
    case "registered":
      return m.settings_layout_global_hotkey_active({}, { locale });
    case "failed_in_use":
      return m.settings_layout_global_hotkey_captured({}, { locale });
    case "failed_permission":
      return m.settings_layout_permission_required({}, { locale });
    case "unsupported":
      return m.settings_layout_global_hotkey_unsupported({}, { locale });
  }
}

function reasonText(
  shell: boolean,
  registration: GlobalRegistration,
  locale: Locale = getLocale()
): string | null {
  if (!shell) return m.settings_layout_requires_desktop_shell({}, { locale });
  if (registration.status === "failed_in_use") {
    return m.settings_layout_unavailable_in_use_by_another_application({}, { locale });
  }
  const { status, reason } = registration;
  if (!reason) return null;
  if (reason === "wayland_portal") return m.settings_layout_wayland_portal_reason({}, { locale });
  if (
    status === "failed_permission" &&
    reason === m.settings_layout_global_hotkey_permission_reason({}, { locale: "en" })
  ) {
    return m.settings_layout_global_hotkey_permission_reason({}, { locale });
  }
  if (status === "unsupported") {
    // A failed shell sync and an unsupported accelerator share this status.
    if (reason === m.settings_layout_global_hotkey_sync_failed({}, { locale: "en" })) {
      return m.settings_layout_global_hotkey_sync_failed({}, { locale });
    }
    if (reason === m.settings_layout_global_hotkey_unsupported_reason({}, { locale: "en" })) {
      return m.settings_layout_global_hotkey_unsupported_reason({}, { locale });
    }
  }
  return reason;
}

export function WindowManagerGlobalHotkeys({
  recorder,
  section,
}: {
  recorder: GlobalShortcutRecorderModel;
  section: WindowManagerSettingsSection;
}) {
  const locale = useLocale();
  const sectionId = useId();

  const shell = isDesktopShell();
  const titleFor = (commandId: string) =>
    section.commands.find(command => command.id === commandId)?.title ?? commandId;
  const permissionRegistration = section.globalShortcuts.find(
    item => item.status === "failed_permission"
  );
  const settingsUrl = permissionRegistration?.settingsUrl;
  const needsAccessibility = shell && permissionRegistration !== undefined;

  return (
    <section className="border-t border-line-soft" data-testid="window-manager-global-hotkeys">
      <span aria-live="polite" className="sr-only">
        {recorder.announcement}
      </span>
      <div className="flex items-center gap-2 border-b border-line-soft px-4 py-3">
        <Globe2 aria-hidden="true" className="size-4 text-subtle" />
        <h3 className="text-body font-medium text-fg">
          {m.settings_layout_global_hotkeys({}, { locale })}
        </h3>
      </div>

      {needsAccessibility ? (
        <Alert className="m-4" variant="warning">
          <AlertTriangle aria-hidden="true" />
          <AlertTitle>
            {m.settings_layout_accessibility_permission_required({}, { locale })}
          </AlertTitle>
          <AlertDescription>
            {m.settings_layout_allow_compozyos_to_register_global_hotkeys_then_return(
              {},
              { locale }
            )}
          </AlertDescription>
          {settingsUrl ? (
            <AlertActions>
              <Button
                nativeButton={false}
                render={
                  <a
                    aria-label={m.settings_layout_open_system_settings({}, { locale })}
                    href={settingsUrl}
                  />
                }
                size="sm"
                variant="secondary"
              >
                {m.settings_layout_open_system_settings({}, { locale })}
                <ExternalLink aria-hidden="true" className="size-3.5" />
              </Button>
            </AlertActions>
          ) : null}
        </Alert>
      ) : null}

      {recorder.error ? (
        <p className="px-4 py-2 text-form-hint text-destructive" role="alert">
          {recorder.error}
        </p>
      ) : null}

      {section.globalShortcuts.length === 0 ? (
        <p className="px-4 py-3 text-form-label text-subtle">
          {m.settings_layout_no_global_hotkeys({}, { locale })}
        </p>
      ) : (
        <div className="divide-y divide-line-soft">
          {section.globalShortcuts.map(registration => {
            const shownChord =
              registration.status === "failed_in_use" && registration.activeChord
                ? registration.activeChord
                : registration.intendedChord;
            const conflict =
              recorder.conflict?.commandId === registration.commandId ? recorder.conflict : null;
            const reason = reasonText(shell, registration, locale);
            const recorderId = `${sectionId}-${registration.commandId}`;
            const chordId = `${recorderId}-chord`;
            return (
              <div className="px-4 py-3" key={registration.commandId}>
                <div className="flex flex-wrap items-center gap-3">
                  <div className="min-w-[min(100%,--spacing(48))] flex-1 wrap-anywhere">
                    <p className="text-body font-medium text-fg">
                      {titleFor(registration.commandId)}
                    </p>
                    <p className="font-mono text-mono-id text-subtle">{registration.commandId}</p>
                  </div>
                  <Button
                    aria-label={m.settings_layout_record_global_hotkey_for_title_for(
                      { title_for: String(titleFor(registration.commandId)) },
                      { locale }
                    )}
                    // The command and then what the button shows: its keys or "Press keys…".
                    aria-labelledby={`${recorderId} ${chordId}`}
                    className="min-w-32 justify-center"
                    disabled={!shell || recorder.saving}
                    id={recorderId}
                    size="sm"
                    type="button"
                    variant="secondary"
                    onClick={() => recorder.start(registration.commandId)}
                  >
                    <span className="contents" id={chordId}>
                      {recorder.recording === registration.commandId ? (
                        m.settings_layout_press_keys({}, { locale })
                      ) : (
                        <ShortcutBindingKeys bindings={[shownChord]} compact />
                      )}
                    </span>
                  </Button>
                  <div className="w-44 max-w-full text-end wrap-anywhere">
                    <p className="text-form-hint text-subtle">
                      {shell && registration.reason === "wayland_portal"
                        ? m.settings_layout_wayland_portal({}, { locale })
                        : statusText(shell, registration.status, locale)}
                    </p>
                    {reason ? (
                      <p className="text-form-hint text-muted-foreground">{reason}</p>
                    ) : null}
                  </div>
                </div>
                {conflict ? (
                  <WindowManagerBindingConflict
                    claim={conflict.chord}
                    consequence={m.settings_layout_overwriting_leaves_title_for_without_a_global_hotkey(
                      { title_for: String(titleFor(conflict.owner)) },
                      { locale }
                    )}
                    ownerTitle={titleFor(conflict.owner)}
                    overwriteLabel={m.settings_layout_overwrite({}, { locale })}
                    testId={`global-hotkey-conflict-${registration.commandId}`}
                    onCancel={recorder.dismissConflict}
                    onOverwrite={recorder.overwrite}
                  />
                ) : null}
              </div>
            );
          })}
        </div>
      )}
      <p className="border-t border-line-soft px-4 py-2 text-form-hint text-muted-foreground">
        {m.settings_layout_physical_keys_non_qwerty_layouts_may_differ_from({}, { locale })}
      </p>
    </section>
  );
}
