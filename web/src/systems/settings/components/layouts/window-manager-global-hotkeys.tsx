import { AlertTriangle, ExternalLink, Globe2 } from "@compozy/ui/icons";

import { Alert, AlertActions, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import {
  isDesktopShell,
  ShortcutBindingKeys,
  type WindowManagerSettingsSection,
} from "@/systems/os";

import type { GlobalShortcutRecorderModel } from "../../hooks/use-global-shortcut-recorder";
import { WindowManagerBindingConflict } from "./window-manager-binding-conflict";

type GlobalRegistration = WindowManagerSettingsSection["globalShortcuts"][number];

function statusText(shell: boolean, status: GlobalRegistration["status"]): string {
  if (!shell) return "desktop only";
  switch (status) {
    case "pending":
      return "checking";
    case "registered":
      return "active";
    case "failed_in_use":
      return "captured";
    case "failed_permission":
      return "permission required";
    case "unsupported":
      return "unsupported";
  }
}

function reasonText(shell: boolean, registration: GlobalRegistration): string | null {
  if (!shell) return "requires desktop shell";
  if (registration.status === "failed_in_use") {
    return "unavailable — in use by another application";
  }
  return registration.reason;
}

export function WindowManagerGlobalHotkeys({
  recorder,
  section,
}: {
  recorder: GlobalShortcutRecorderModel;
  section: WindowManagerSettingsSection;
}) {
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
        <h3 className="text-body font-medium text-fg">Global hotkeys</h3>
      </div>

      {needsAccessibility ? (
        <Alert className="m-4" variant="warning">
          <AlertTriangle aria-hidden="true" />
          <AlertTitle>Accessibility permission required</AlertTitle>
          <AlertDescription>
            Allow CompozyOS to register global hotkeys, then return here to retry.
          </AlertDescription>
          {settingsUrl ? (
            <AlertActions>
              <Button
                nativeButton={false}
                render={<a aria-label="Open System Settings" href={settingsUrl} />}
                size="sm"
                variant="secondary"
              >
                Open System Settings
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
        <p className="px-4 py-3 text-form-label text-subtle">No global hotkeys</p>
      ) : (
        <div className="divide-y divide-line-soft">
          {section.globalShortcuts.map(registration => {
            const shownChord =
              registration.status === "failed_in_use" && registration.activeChord
                ? registration.activeChord
                : registration.intendedChord;
            const conflict =
              recorder.conflict?.commandId === registration.commandId ? recorder.conflict : null;
            const reason = reasonText(shell, registration);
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
                    aria-label={`Record global hotkey for ${titleFor(registration.commandId)}`}
                    className="min-w-32 justify-center"
                    disabled={!shell || recorder.saving}
                    size="sm"
                    type="button"
                    variant="secondary"
                    onClick={() => recorder.start(registration.commandId)}
                  >
                    {recorder.recording === registration.commandId ? (
                      "Press keys…"
                    ) : (
                      <ShortcutBindingKeys bindings={[shownChord]} compact />
                    )}
                  </Button>
                  <div className="w-44 max-w-full text-end wrap-anywhere">
                    <p className="text-form-hint text-subtle">
                      {statusText(shell, registration.status)}
                    </p>
                    {reason ? (
                      <p className="text-form-hint text-muted-foreground">{reason}</p>
                    ) : null}
                  </div>
                </div>
                {conflict ? (
                  <WindowManagerBindingConflict
                    claim={conflict.chord}
                    consequence={`Overwriting leaves ${titleFor(conflict.owner)} without a global hotkey.`}
                    ownerTitle={titleFor(conflict.owner)}
                    overwriteLabel="Overwrite"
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
        physical keys — non-QWERTY layouts may differ from the printed legend
      </p>
    </section>
  );
}
