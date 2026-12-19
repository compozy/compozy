import * as m from "@compozy/i18n/messages/profiles";
import { useLocale } from "@compozy/i18n/react";
import type { Ref } from "react";
import { Check, Palette, Plus } from "@compozy/ui/icons";

import {
  Button,
  cn,
  Command,
  CommandGroup,
  CommandItem,
  CommandList,
  CommandSeparator,
  ItemSkeleton,
  SkeletonRegion,
} from "@compozy/ui";

import { profileBoundaryAnswer } from "../lib/profile-copy";
import type { ProfileRow } from "../lib/profile-rows";
import { ProfileGlyph } from "./profile-glyph";

export interface ProfileSwitcherMenuProps {
  rows: readonly ProfileRow[];
  aggregate: boolean;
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
  /** The menu root; a host popover focuses it on open so arrow keys move the selection. */
  ref?: Ref<HTMLDivElement>;
}

export function ProfileSwitcherMenu({
  rows,
  aggregate,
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
  ref,
}: ProfileSwitcherMenuProps) {
  const locale = useLocale();
  const showAggregate = aggregate || rows.length > 1 || archivedCount > 0;

  return (
    <Command className="bg-transparent p-0 shadow-none" ref={ref}>
      <CommandList className="max-h-none">
        {isLoading ? (
          <SkeletonRegion label={m.profiles_loading_profiles({}, { locale })}>
            <ItemSkeleton className="py-1.5" count={3} description={false} size="xs" />
          </SkeletonRegion>
        ) : error ? (
          <div
            className="flex flex-col items-center gap-2 px-2 py-4 text-center text-small-body text-destructive"
            role="alert"
          >
            <span>{error.message}</span>
            {onRetry ? (
              <Button onClick={onRetry} size="sm" type="button" variant="ghost">
                {m.profiles_retry({}, { locale })}
              </Button>
            ) : null}
          </div>
        ) : null}
        <CommandGroup className="p-0">
          {rows.map(row => (
            <CommandItem
              key={row.name}
              value={row.name}
              disabled={!manageable || row.disabledReason !== ""}
              onSelect={() => {
                if (manageable) onSelectProfile(row.name);
              }}
              data-testid={`profile-switcher-option-${row.name}`}
              aria-current={row.current && !aggregate ? "true" : undefined}
              className="group/profile-row"
            >
              <ProfileGlyph
                decorative
                size="sm"
                name={row.name}
                color={row.color}
                icon={row.icon}
                emoji={row.emoji}
                current={row.current && !aggregate}
                needsSetup={row.needsSetup}
              />
              <span className="min-w-0 wrap-anywhere whitespace-normal">{row.name}</span>
              {row.disabledReason !== "" ? (
                <span className="ms-auto shrink-0 text-form-hint font-medium text-warning">
                  {row.archived
                    ? m.profiles_archived({}, { locale })
                    : m.profiles_needs_setup({}, { locale })}
                </span>
              ) : manageable && onEditProfile ? (
                // Touch needs both the current marker and a visible edit target.
                // A fine pointer can reveal the action in the marker’s place.
                <span className="relative -my-1 ms-auto grid size-button-icon-xs shrink-0 place-items-center pointer-coarse:flex pointer-coarse:size-auto pointer-coarse:items-center pointer-coarse:gap-1">
                  {row.current && !aggregate ? (
                    <Check
                      aria-hidden="true"
                      className={cn(
                        "size-3 shrink-0 text-fg transition-opacity",
                        "group-hover/profile-row:opacity-0 group-data-[selected=true]/profile-row:opacity-0 group-focus-within/profile-row:opacity-0 pointer-coarse:opacity-100!"
                      )}
                    />
                  ) : null}
                  <Button
                    size="icon-xs"
                    variant="ghost"
                    aria-label={m.profiles_edit_identity_for({ name: row.name }, { locale })}
                    data-testid={`profile-switcher-edit-${row.name}`}
                    onClick={event => {
                      event.stopPropagation();
                      onEditProfile(row.name);
                    }}
                    className={cn(
                      "absolute inset-0 opacity-0 transition-opacity focus-visible:opacity-100 pointer-coarse:static pointer-coarse:size-10 pointer-coarse:opacity-100",
                      "group-hover/profile-row:opacity-100 group-data-[selected=true]/profile-row:opacity-100"
                    )}
                  >
                    <Palette aria-hidden="true" />
                  </Button>
                </span>
              ) : row.current && !aggregate ? (
                <Check aria-hidden="true" className="ms-auto size-3.5 shrink-0 text-fg" />
              ) : null}
            </CommandItem>
          ))}
        </CommandGroup>
        <CommandSeparator className="my-1" />
        <CommandGroup className="p-0">
          {showAggregate ? (
            <CommandItem
              value="__all-profiles"
              onSelect={onSelectAggregate}
              data-testid="profile-switcher-all"
              aria-current={aggregate ? "true" : undefined}
            >
              <ProfileGlyph
                decorative
                size="sm"
                aggregate
                name={m.profiles_all_profiles({}, { locale })}
              />
              <span>{m.profiles_all_profiles({}, { locale })}</span>
              {aggregate ? (
                <Check aria-hidden="true" className="ms-auto size-3.5 shrink-0 text-fg" />
              ) : null}
            </CommandItem>
          ) : null}
          {manageable ? (
            <CommandItem
              value="__create-profile"
              onSelect={onCreate}
              data-testid="profile-switcher-create"
            >
              <span
                aria-hidden="true"
                className="grid size-profile-glyph-sm shrink-0 place-items-center"
              >
                <Plus className="size-3.5 text-subtle" />
              </span>
              <span>{m.profiles_create_profile_2({}, { locale })}</span>
            </CommandItem>
          ) : null}
        </CommandGroup>
      </CommandList>
      {archivedCount > 0 ? (
        <div className="flex items-center gap-1.5 px-2 pt-1 pb-1 text-micro text-faint">
          <span>
            {archivedCount === 1
              ? m.profiles_1_archived({}, { locale })
              : m.profiles_archived_3(
                  { archivedCount: archivedCount.toLocaleString(locale) },
                  { locale }
                )}
          </span>
          <span aria-hidden="true">·</span>
          <button
            type="button"
            onClick={onOpenSettings}
            data-testid="profile-switcher-settings-link"
            className={cn(
              "text-muted-foreground underline underline-offset-2 outline-none",
              "hover:text-fg focus-visible:shadow-focus-ring"
            )}
          >
            {m.profiles_settings({}, { locale })}
          </button>
        </div>
      ) : null}
      <p className="-mx-1 mt-1 border-t border-line px-3 pt-2 pb-1.5 text-micro leading-normal text-subtle">
        {profileBoundaryAnswer(locale)}
      </p>
    </Command>
  );
}

function ProfileSwitcherOption({
  row,
  current,
  manageable,
  onSelectProfile,
  onEditProfile,
}: Pick<ProfileSwitcherMenuProps, "onSelectProfile" | "onEditProfile"> & {
  row: ProfileRow;
  current: boolean;
  manageable: boolean;
}) {
  const locale = useLocale();
  return (
    <CommandItem
      value={row.name}
      disabled={!manageable || row.disabledReason !== ""}
      onSelect={() => {
        if (manageable) onSelectProfile(row.name);
      }}
      data-testid={`profile-switcher-option-${row.name}`}
      aria-current={current ? "true" : undefined}
      className="group/profile-row"
    >
      <ProfileGlyph
        decorative
        size="sm"
        name={row.name}
        color={row.color}
        icon={row.icon}
        emoji={row.emoji}
        current={current}
        needsSetup={row.needsSetup}
      />
      <span className="min-w-0 wrap-anywhere whitespace-normal">{row.name}</span>
      {row.disabledReason !== "" ? (
        <span className="ms-auto shrink-0 text-form-hint font-medium text-warning">
          {row.archived
            ? m.profiles_archived({}, { locale })
            : m.profiles_needs_setup({}, { locale })}
        </span>
      ) : manageable && onEditProfile ? (
        // Touch needs both the current marker and a visible edit target.
        // A fine pointer can reveal the action in the marker’s place.
        <span className="relative -my-1 ms-auto grid size-button-icon-xs shrink-0 place-items-center pointer-coarse:flex pointer-coarse:size-auto pointer-coarse:items-center pointer-coarse:gap-1">
          {current ? (
            <Check
              aria-hidden="true"
              className={cn(
                "size-3 shrink-0 text-fg transition-opacity",
                "group-hover/profile-row:opacity-0 group-data-[selected=true]/profile-row:opacity-0 group-focus-within/profile-row:opacity-0 pointer-coarse:opacity-100!"
              )}
            />
          ) : null}
          <Button
            size="icon-xs"
            variant="ghost"
            aria-label={m.profiles_edit_identity_for({ name: row.name }, { locale })}
            data-testid={`profile-switcher-edit-${row.name}`}
            onClick={event => {
              event.stopPropagation();
              onEditProfile(row.name);
            }}
            className={cn(
              "absolute inset-0 opacity-0 transition-opacity focus-visible:opacity-100 pointer-coarse:static pointer-coarse:size-10 pointer-coarse:opacity-100",
              "group-hover/profile-row:opacity-100 group-data-[selected=true]/profile-row:opacity-100"
            )}
          >
            <Palette aria-hidden="true" />
          </Button>
        </span>
      ) : current ? (
        <Check aria-hidden="true" className="ms-auto size-3.5 shrink-0 text-fg" />
      ) : null}
    </CommandItem>
  );
}
