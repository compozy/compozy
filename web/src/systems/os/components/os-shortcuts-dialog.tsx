import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { LockKeyhole } from "@compozy/ui/icons";
import { Fragment } from "react";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Eyebrow,
  Kbd,
  Pill,
  dialogShellClass,
} from "@compozy/ui";

import { usePaletteRegistry } from "../hooks/use-palette-registry";
import { useDesktop } from "../hooks/use-desktop";
import { useOsShell } from "../hooks/use-os-shell";
import { registryShortcutActions } from "../lib/cmd-palette-shortcut-actions";
import { paletteSectionLabel } from "../lib/palette-section-label";
import { CORE_SHORTCUT_SOURCE, groupShortcutRowsBySource } from "../lib/shortcut-source-groups";
import { windowManagerCommandsAvailable } from "../lib/window-manager-command-availability";
import {
  deriveShortcutCheatsheet,
  primaryShortcutModifier,
  shortcutLabel,
} from "../lib/window-manager-shortcuts";
import { ShortcutBindingKeys } from "./shortcut-binding-keys";

export interface OsShortcutsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const SURFACE_LOCAL_ROWS = (locale: Locale) =>
  [
    {
      id: "permission.decide",
      get label() {
        return m.shell_approve_deny_permission({}, { locale });
      },
      keys: ["1", "4"],
    },
    {
      id: "composer.steer",
      get label() {
        return m.shell_steer_the_agent({}, { locale });
      },
      keys: ["meta+Enter"],
    },
    {
      id: "composer.focus",
      get label() {
        return m.shell_focus_composer({}, { locale });
      },
      keys: ["/"],
    },
  ] as const;

/** Live daemon keymap plus the current surface's fixed, read-only controls. */
export function OsShortcutsDialog({ open, onOpenChange }: OsShortcutsDialogProps) {
  const locale = useLocale();
  const { coordinator } = useOsShell();
  const registry = usePaletteRegistry();
  const windowManagerConfig = useDesktop(state => state.windowManagerConfig);
  const canOpenApps = useDesktop(windowManagerCommandsAvailable);
  const overrides = windowManagerConfig?.shortcuts ?? {};
  const rows = deriveShortcutCheatsheet(
    windowManagerConfig?.effectiveShortcuts ?? {},
    overrides,
    registryShortcutActions(registry),
    locale
  );
  const primaryModifier = primaryShortcutModifier(
    typeof navigator === "undefined" ? "" : navigator.platform
  );
  // Grouped by contributing source, then by area. The source band is drawn only
  // when something beyond core contributes, so a core-only install keeps the
  // plain area grid instead of gaining a header that names nothing.
  const sourceGroups = groupShortcutRowsBySource(rows, locale);
  const showSourceBands = sourceGroups.length > 1;

  const openShortcutSettings = () => {
    if (!canOpenApps) return;
    onOpenChange(false);
    void coordinator.userOpen({
      app: "settings",
      route: { pathname: "/settings/shortcuts", search: {} },
    });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        unframed
        className={`flex flex-col ${dialogShellClass("lg")}`}
        data-testid="os-shortcuts-dialog"
      >
        <DialogHeader variant="ruled">
          <div className="flex min-w-0 flex-wrap items-center gap-2 pe-10">
            <DialogTitle>{m.shell_keyboard_shortcuts({}, { locale })}</DialogTitle>
            <Pill size="xs" tone="neutral">
              {m.shell_live_keymap({}, { locale })}
            </Pill>
          </div>
          <DialogDescription className="sr-only">
            {m.shell_defaults_overrides_and_surface_local_keyboard_controls_in({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <div className="@container/shortcuts min-h-0 min-w-0 flex-1 overflow-y-auto overscroll-contain px-5 py-4">
          <div className="grid items-start gap-x-8 gap-y-5 @2xl/shortcuts:grid-cols-2">
            {sourceGroups.map(sourceGroup => (
              <Fragment key={sourceGroup.source}>
                {showSourceBands ? (
                  <Eyebrow
                    className="text-faint @2xl/shortcuts:col-span-2"
                    data-testid={`os-shortcut-source-${sourceGroup.source}`}
                  >
                    {sourceGroup.label}
                  </Eyebrow>
                ) : null}
                {sourceGroup.sections.map(group => (
                  <section className="min-w-0" key={group.title}>
                    <Eyebrow className="mb-1.5 text-subtle">
                      {sourceGroup.source === CORE_SHORTCUT_SOURCE
                        ? paletteSectionLabel(group.title, locale)
                        : group.title}
                    </Eyebrow>
                    <dl className="overflow-hidden rounded-lg bg-sunken">
                      {group.rows.map(row => (
                        <div
                          className="flex min-h-8 min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1 border-t border-line-soft px-3 py-1.5 first:border-t-0"
                          data-overridden={row.overridden ? "true" : undefined}
                          data-testid={`os-shortcut-row-${row.id}`}
                          key={row.id}
                        >
                          <dt className="min-w-0 flex-[1_1_8rem] wrap-anywhere text-small-body text-fg">
                            {row.label}
                            {row.alias ? (
                              <span className="text-muted-foreground"> ({row.alias})</span>
                            ) : null}
                            {row.overridden ? (
                              <span className="ms-1.5 text-eyebrow text-muted-foreground">
                                {m.shell_override({}, { locale })}
                              </span>
                            ) : null}
                          </dt>
                          <dd className="ms-auto min-w-0 max-w-full">
                            <ShortcutBindingKeys
                              bindings={row.bindings}
                              overridden={row.overridden}
                            />
                          </dd>
                        </div>
                      ))}
                    </dl>
                  </section>
                ))}
              </Fragment>
            ))}
            <section className="min-w-0 @2xl/shortcuts:col-span-2">
              <Eyebrow className="mb-1.5 inline-flex items-center gap-1.5 text-subtle">
                <LockKeyhole aria-hidden="true" className="size-3" />
                {m.shell_in_this_surface_session_window({}, { locale })}
              </Eyebrow>
              <dl className="grid overflow-hidden rounded-lg bg-sunken @2xl/shortcuts:grid-cols-3">
                {SURFACE_LOCAL_ROWS(locale).map(row => (
                  <div
                    className="flex min-h-9 min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1 border-t border-line-soft px-3 py-1.5 first:border-t-0 @2xl/shortcuts:border-t-0 @2xl/shortcuts:border-s @2xl/shortcuts:first:border-s-0"
                    data-testid={`os-shortcut-local-${row.id}`}
                    key={row.id}
                  >
                    <dt className="text-small-body text-fg">{row.label}</dt>
                    <dd className="inline-flex flex-wrap gap-1">
                      {row.keys.map(key => (
                        <Kbd key={key}>
                          {key.includes("+") ? shortcutLabel(key, primaryModifier) : key}
                        </Kbd>
                      ))}
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
          </div>
        </div>
        <DialogFooter className="justify-between sm:flex-wrap sm:items-center" variant="ruled">
          <span className="text-form-hint text-muted-foreground">
            {m.shell_surface_local_rows_are_read_only({}, { locale })}
          </span>
          <Button
            data-testid="os-shortcuts-edit"
            disabled={!canOpenApps}
            type="button"
            variant="secondary"
            onClick={openShortcutSettings}
          >
            {m.shell_edit_shortcuts({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
