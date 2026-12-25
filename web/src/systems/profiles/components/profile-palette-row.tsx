import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";

import type { ProfileRow } from "../lib/profile-rows";
import { ProfileGlyph } from "./profile-glyph";

export interface ProfilePaletteRowProps {
  row: ProfileRow;
  /** What the row says when it has no state of its own, such as "current". */
  meta?: string;
}

/**
 * One profile in the command palette.
 *
 * An unavailable row carries its typed reason in a structured slot and never
 * fades: only its name is quieter. The reason of a profile that needs setup is a
 * warning. An archived profile is a normal state, and its row still works.
 */
export function ProfilePaletteRow({ row, meta }: ProfilePaletteRowProps) {
  const locale = useLocale();
  return (
    <span
      className="flex min-w-0 flex-1 items-center gap-3"
      data-slot="profile-palette-row"
      data-profile={row.name}
    >
      <span className="grid size-5 shrink-0 place-items-center">
        <ProfileGlyph
          decorative
          size="sm"
          name={row.name}
          color={row.color}
          icon={row.icon}
          emoji={row.emoji}
          current={row.current}
          needsSetup={row.needsSetup}
        />
      </span>
      <span className={cn("truncate", row.needsSetup && "text-muted-foreground")}>{row.name}</span>
      {row.disabledReason !== "" ? (
        <span
          data-slot="os-palette-reason"
          className={cn(
            "ml-auto shrink-0 text-micro font-medium",
            row.archived ? "text-subtle" : "text-warning"
          )}
        >
          {row.archived
            ? m.profiles_archived({}, { locale })
            : m.profiles_needs_setup({}, { locale })}
        </span>
      ) : meta ? (
        <span className="ml-auto shrink-0 text-micro text-subtle">{meta}</span>
      ) : null}
    </span>
  );
}
