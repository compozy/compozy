import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";
import { UserRound } from "@compozy/ui/icons";

import {
  cn,
  CommandSelect,
  PopoverContent,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { ProfileRow } from "../lib/profile-rows";
import { ProfileGlyph } from "./profile-glyph";
import { ProfileSwitcherMenu } from "./profile-switcher-menu";

export interface ProfileSwitcherProps {
  rows: readonly ProfileRow[];
  /** Whose work is showing: a profile name, or the aggregate. */
  activeName: string;
  aggregate: boolean;
  /** With only `default`, the trigger is a neutral icon button (US-007.EC-2). */
  quiet: boolean;
  archivedCount: number;
  onSelectProfile: (name: string) => void;
  onSelectAggregate: () => void;
  onCreate: () => void;
  onEditProfile?: (name: string) => void;
  onOpenSettings: () => void;
  manageable?: boolean;
  isLoading?: boolean;
  error?: Error | null;
  onRetry?: () => void;
}

/**
 * Rail-foot profile switcher (D6): a 40px rail item, quiet (a neutral person
 * glyph) until a second active profile exists, then the active identity glyph.
 * The name rides in the accessible name and the tooltip beside the rail.
 */
export function ProfileSwitcher({
  rows,
  activeName,
  aggregate,
  quiet,
  archivedCount,
  onSelectProfile,
  onSelectAggregate,
  onCreate,
  onEditProfile,
  onOpenSettings,
  manageable = true,
  isLoading = false,
  error = null,
  onRetry,
}: ProfileSwitcherProps) {
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const active = rows.find(row => row.name === activeName);
  const shownName = aggregate ? m.profiles_all_profiles({}, { locale }) : activeName;

  const close = (run: () => void) => () => {
    setOpen(false);
    run();
  };

  return (
    <CommandSelect open={open} onOpenChange={setOpen}>
      <Tooltip>
        <PopoverTrigger
          render={
            <TooltipTrigger
              render={
                <button
                  type="button"
                  data-slot="os-rail-profile"
                  data-testid="os-menubar-profile"
                  aria-label={
                    quiet
                      ? m.profiles_profile({}, { locale })
                      : m.profiles_profile_2({ shownName }, { locale })
                  }
                  className={cn(
                    "grid size-rail-item shrink-0 place-items-center rounded-lg text-muted-foreground outline-none",
                    "transition-[background-color,color] duration-base ease-spring",
                    "hover:bg-rail-hover hover:text-fg focus-visible:shadow-focus-ring",
                    "data-[popup-open]:bg-rail-selected data-[popup-open]:text-fg"
                  )}
                />
              }
            />
          }
        >
          {quiet ? (
            <UserRound aria-hidden="true" className="size-4" />
          ) : (
            <ProfileGlyph
              decorative
              name={shownName}
              aggregate={aggregate}
              {...(active ? { color: active.color, icon: active.icon, emoji: active.emoji } : {})}
            />
          )}
        </PopoverTrigger>
        <TooltipContent side="right" sideOffset={10}>
          {quiet ? m.profiles_profile({}, { locale }) : shownName}
        </TooltipContent>
      </Tooltip>
      <PopoverContent
        side="right"
        align="end"
        className="w-70 p-1"
        data-testid="os-menubar-profile-menu"
        aria-label={m.profiles_profiles({}, { locale })}
        initialFocus={menuRef}
      >
        <ProfileSwitcherMenu
          ref={menuRef}
          rows={rows}
          aggregate={aggregate}
          archivedCount={archivedCount}
          onSelectProfile={name => close(() => onSelectProfile(name))()}
          onSelectAggregate={close(onSelectAggregate)}
          onCreate={close(onCreate)}
          {...(onEditProfile
            ? { onEditProfile: (name: string) => close(() => onEditProfile(name))() }
            : {})}
          onOpenSettings={close(onOpenSettings)}
          manageable={manageable}
          isLoading={isLoading}
          error={error}
          onRetry={onRetry}
        />
      </PopoverContent>
    </CommandSelect>
  );
}
