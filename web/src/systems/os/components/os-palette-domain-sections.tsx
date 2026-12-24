import * as m from "@compozy/i18n/messages/shell";
import { paletteSectionLabel } from "../lib/palette-section-label";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { CommandGroup, CommandItem } from "@compozy/ui";

import { ProfileOwnerTag } from "@/systems/profiles";

import type {
  OsPaletteDomainRow,
  OsPaletteDomainSection,
} from "../hooks/use-os-palette-domain-search";
import { getOsAppDescriptor } from "../lib/app-catalog";
import { paletteRootGroupClass, paletteRowClass } from "../lib/palette-view-inset";
import { OsPaletteRowsSkeleton } from "./os-palette-skeletons";

export interface OsPaletteDomainSectionsProps {
  readonly sections: readonly OsPaletteDomainSection[];
  /** The groups follow the results of a session search. */
  readonly searching?: boolean;
  onOpen(row: OsPaletteDomainRow): void;
}

export function OsPaletteDomainSections({
  sections,
  searching = false,
  onOpen,
}: OsPaletteDomainSectionsProps) {
  const locale = useLocale();
  return sections.map(section => {
    if (!section.loading && section.error === null && section.rows.length === 0) return null;
    return (
      <CommandGroup
        className={paletteRootGroupClass(searching)}
        data-testid={`os-palette-domain-${section.title.toLowerCase().replaceAll(" ", "-")}`}
        heading={paletteSectionLabel(section.title, locale)}
        key={section.title}
      >
        {section.error === null ? null : (
          <CommandItem
            className={`${paletteRowClass} text-eyebrow text-destructive`}
            data-testid={`os-palette-domain-error-${section.title.toLowerCase().replaceAll(" ", "-")}`}
            disabled
            forceMount
            value={`${section.title}:error`}
          >
            <AlertCircle className="size-3.5 shrink-0" />
            {section.error}
          </CommandItem>
        )}
        {section.rows.map(row => {
          const Icon = row.icon ?? getOsAppDescriptor(row.app).icon;
          return (
            <CommandItem
              className={paletteRowClass}
              data-palette-row={row.key}
              data-testid={`os-palette-domain-row-${row.key}`}
              forceMount
              key={row.key}
              value={row.key}
              onSelect={() => onOpen(row)}
            >
              <Icon className="size-3.5 shrink-0 text-muted-foreground" />
              <span className="min-w-0 truncate leading-none">{row.label}</span>
              {row.detail ? (
                <span className="ml-auto max-w-48 shrink truncate text-eyebrow text-subtle">
                  {row.detail}
                </span>
              ) : null}
              {row.workspaceLabel ? (
                <span className="shrink-0 text-eyebrow text-faint">{row.workspaceLabel}</span>
              ) : null}
              {row.owner ? <ProfileOwnerTag owner={row.owner} /> : null}
            </CommandItem>
          );
        })}
        {section.loading ? (
          // Rows already in place stay put: a read still out for the rest trails them as one row.
          <OsPaletteRowsSkeleton
            count={section.rows.length === 0 ? 3 : 1}
            label={m.shell_loading(
              { paletteSectionLabel: paletteSectionLabel(section.title, locale).toLowerCase() },
              { locale }
            )}
          />
        ) : null}
        {section.total > section.rows.length ? (
          <div className="px-3 py-1 text-eyebrow text-faint">
            {m.shell_of_shown(
              {
                shown: section.rows.length.toLocaleString(locale),
                total: section.total.toLocaleString(locale),
              },
              { locale }
            )}
          </div>
        ) : null}
      </CommandGroup>
    );
  });
}
