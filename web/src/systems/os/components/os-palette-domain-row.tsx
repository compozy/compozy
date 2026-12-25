import { useLocale } from "@compozy/i18n/react";
import { paletteStatusLabel } from "../lib/palette-status-label";
import { KindIcon, Pill } from "@compozy/ui";

import { statusTone } from "@/lib/status-tone";
import { ProfileOwnerTag } from "@/systems/profiles";

import type { OsPaletteDomainRow } from "../hooks/use-os-palette-domain-search";
import { getOsAppDescriptor } from "../lib/app-catalog";
import { OsPaletteRowMark } from "./os-palette-row-mark";

export function OsPaletteDomainRow({ row }: { row: OsPaletteDomainRow }) {
  const locale = useLocale();
  const descriptor = getOsAppDescriptor(row.app);
  return (
    <div className="flex min-w-0 flex-1 items-center gap-3">
      <OsPaletteRowMark>
        <KindIcon
          className="text-current"
          fallback={descriptor.icon}
          kind={row.app}
          size="sm"
          {...(row.icon ? { icon: row.icon } : {})}
        />
      </OsPaletteRowMark>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <div className="truncate text-small-body leading-tight font-medium text-fg">
          {row.label}
        </div>
        {row.detail || row.workspaceLabel ? (
          <div className="truncate text-eyebrow leading-snug text-muted-foreground">
            {[row.detail, row.workspaceLabel].filter(Boolean).join(" · ")}
          </div>
        ) : null}
      </div>
      {row.status ? (
        <Pill
          data-testid="os-palette-domain-status"
          form="plain"
          size="xs"
          tone={statusTone(row.status)}
        >
          <Pill.Dot />
          {paletteStatusLabel(row.status, locale)}
        </Pill>
      ) : null}
      {row.owner ? <ProfileOwnerTag owner={row.owner} /> : null}
    </div>
  );
}
