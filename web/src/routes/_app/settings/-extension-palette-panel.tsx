import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import { ShortcutBindingKeys } from "@/systems/os";
import { SettingsGroup, type SettingsHooksExtensionsInstalled } from "@/systems/settings";
import { MonoId, Pill, cn } from "@compozy/ui";

interface ExtensionPalettePanelProps {
  extension: SettingsHooksExtensionsInstalled;
}

function extensionDisplayName(name: string): string {
  return name.length > 0 ? `${name[0].toUpperCase()}${name.slice(1)}` : name;
}

function contributionReason(extension: SettingsHooksExtensionsInstalled): string | null {
  const palette = extension.palette;
  if (!palette) return null;
  const reason = [...palette.commands, ...palette.views].find(item => item.reason)?.reason;
  return reason ?? null;
}

export function ExtensionPalettePanel({ extension }: ExtensionPalettePanelProps) {
  const locale = useLocale();

  const palette = extension.palette;
  if (!palette || (palette.commands.length === 0 && palette.views.length === 0)) return null;

  const reason = contributionReason(extension);
  const unavailable = reason !== null;
  return (
    <section
      aria-label={m.web_routes_name_palette_contributions({ name: extension.name }, { locale })}
      className={cn(
        "overflow-hidden rounded-lg bg-card wrap-anywhere shadow-card",
        unavailable && "text-muted-foreground"
      )}
      data-testid={`extension-palette-${extension.name}`}
    >
      <header className="flex items-start justify-between gap-3 border-b border-line-soft px-4 py-3">
        <div className="min-w-0">
          <h3 className="text-body font-medium text-fg">{extensionDisplayName(extension.name)}</h3>
          <MonoId
            className="mt-0.5 block text-faint"
            preserveCase
            value={`ext.${extension.name}`}
          />
        </div>
      </header>

      {reason ? (
        <div
          className="flex items-center gap-1.5 border-b border-line-soft bg-warning-tint px-4 py-2 text-form-hint text-warning"
          role="status"
        >
          <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0" />
          <span>{reason}</span>
        </div>
      ) : null}

      <div className={cn(unavailable && "opacity-55")}>
        {palette.commands.map(command => (
          <div
            className="flex min-h-10 flex-wrap items-center justify-between gap-x-4 gap-y-1.5 border-b border-line-soft px-4 py-2 last:border-b-0"
            data-testid={`extension-palette-command-${command.id}`}
            key={command.id}
          >
            <span className="min-w-0 grow basis-40 text-small-body text-fg">{command.title}</span>
            {command.default_dormant ? (
              <div className="ms-auto flex min-w-0 flex-col items-end gap-0.5 text-end">
                <span className="inline-flex items-center gap-1 font-mono text-badge text-warning">
                  <TriangleAlert aria-hidden="true" className="size-3" />
                  {m.web_routes_dormant({}, { locale })}
                </span>
                <span className="text-form-hint text-muted-foreground">
                  {m.web_routes_default_unavailable_conflicts_with({}, { locale })}
                  {command.conflict_with}
                </span>
              </div>
            ) : command.bindings.length > 0 ? (
              <ShortcutBindingKeys bindings={command.bindings} compact />
            ) : (
              <span className="font-mono text-mono-id text-subtle">
                {m.web_routes_unbound({}, { locale })}
              </span>
            )}
          </div>
        ))}
      </div>

      {palette.views.length > 0 ? (
        <>
          <div className="eyebrow border-y border-line-soft bg-sunken px-4 py-2 text-muted-foreground">
            {m.web_routes_views({}, { locale })}
          </div>
          <div className={cn(unavailable && "opacity-55")}>
            {palette.views.map(view => (
              <div
                className="flex min-h-10 flex-wrap items-center justify-between gap-x-4 gap-y-1.5 border-b border-line-soft px-4 py-2 last:border-b-0"
                data-testid={`extension-palette-view-${view.id}`}
                key={view.id}
              >
                <span className="min-w-0 grow basis-40 text-small-body text-fg">{view.title}</span>
                <Pill size="xs">{m.web_routes_view({}, { locale })}</Pill>
              </div>
            ))}
          </div>
        </>
      ) : null}
    </section>
  );
}

export function ExtensionPalettePanels({
  extensions,
}: {
  extensions: readonly SettingsHooksExtensionsInstalled[];
}) {
  const locale = useLocale();

  const contributors = extensions.filter(
    ({ palette }) =>
      palette !== null &&
      palette !== undefined &&
      (palette.commands.length > 0 || palette.views.length > 0)
  );
  if (contributors.length === 0) return null;
  return (
    <SettingsGroup
      bare
      data-testid="settings-page-extensions-palette-section"
      title={m.web_routes_palette({}, { locale })}
    >
      <div className="flex flex-col gap-3">
        {contributors.map(extension => (
          <ExtensionPalettePanel extension={extension} key={extension.name} />
        ))}
      </div>
    </SettingsGroup>
  );
}
