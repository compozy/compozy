import { KindIcon, Pill } from "@compozy/ui";

import { statusTone } from "@/lib/status-tone";

import { cmdPaletteIconRegistry, isEmojiIcon } from "../lib/cmd-palette-icons";
import type { CmdPaletteViewRow } from "../lib/cmd-palette-types";
import { OsPaletteRowMark } from "./os-palette-row-mark";

export function PaletteListRow({ row }: { row: CmdPaletteViewRow }) {
  return (
    <div className="flex min-w-0 flex-1 items-center gap-3">
      <OsPaletteRowMark>
        <RowIcon icon={row.icon} />
      </OsPaletteRowMark>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <div className="truncate text-small-body leading-tight font-medium text-fg">
          {row.title}
        </div>
        {row.subtitle ? (
          <div className="truncate text-eyebrow leading-snug text-muted-foreground">
            {row.subtitle}
          </div>
        ) : null}
      </div>
      {row.accessories?.map(accessory => (
        <span key={accessory} className="shrink-0 text-small-body text-muted-foreground">
          {accessory}
        </span>
      ))}
      {row.badge ? (
        <Pill form="plain" size="xs" tone={statusTone(row.badge.tone)}>
          <Pill.Dot />
          {row.badge.label}
        </Pill>
      ) : null}
    </div>
  );
}

function RowIcon({ icon }: { icon?: string }) {
  if (icon && isEmojiIcon(icon)) {
    return (
      <span aria-hidden="true" className="text-small-body leading-none">
        {icon}
      </span>
    );
  }
  const token = icon?.trim();
  const Glyph = token ? cmdPaletteIconRegistry[token] : undefined;
  if (Glyph) {
    return <Glyph aria-hidden="true" className="size-4" />;
  }
  return <KindIcon className="text-current" kind={icon ?? "item"} size="sm" />;
}
