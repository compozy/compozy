import * as m from "@compozy/i18n/messages/profiles";
import { shell_commands_back } from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { Layers, Plus, type LucideIcon } from "@compozy/ui/icons";

import {
  Button,
  foldSearchText,
  searchTextIncludes,
  ItemSkeleton,
  SkeletonRegion,
} from "@compozy/ui";

import { ProfilePaletteRow } from "../components/profile-palette-row";
import {
  activeProfiles,
  archivedProfiles,
  toProfileRows,
  type ProfileRow,
} from "../lib/profile-rows";
import { openProfileDialog } from "../stores/profile-dialog-store";
import { useActiveProfileView, useSwitchProfile } from "./use-profile-selection";
import { useProfiles } from "./use-profiles";

/**
 * Row contract of the palette view stack, restated structurally.
 *
 * The `os` system owns the shell; this controller only has to produce rows in
 * its shape. Restating the fields keeps `profiles` from importing the OS
 * palette, which would close an import cycle back through this barrel.
 */
export interface ProfilesPaletteViewRow {
  readonly value: string;
  readonly testId: string;
  readonly node: React.ReactNode;
  readonly disabled?: boolean;
  onSelect(): void;
}

export interface ProfilesPaletteViewContent {
  readonly rows: readonly ProfilesPaletteViewRow[];
  readonly header: React.ReactNode | null;
  readonly empty: React.ReactNode;
  readonly awaitingRows: boolean;
  readonly note: React.ReactNode | null;
  readonly backHint: string;
  readonly resetKey: string;
  onEmptyQueryBackspace(): boolean;
}

export interface UseProfilesPaletteViewInput {
  query: string;
  onDismiss(): void;
}

function matches(row: ProfileRow, query: string): boolean {
  const needle = foldSearchText(query.trim());
  return searchTextIncludes(row.name, needle);
}

function rowNode(row: ProfileRow, meta?: string) {
  return <ProfilePaletteRow row={row} {...(meta ? { meta } : {})} />;
}

/** An action of the view, with its glyph in the mark column of the profile rows. */
function actionNode(Icon: LucideIcon, label: string) {
  return (
    <span className="flex min-w-0 flex-1 items-center gap-3">
      <span className="grid size-5 shrink-0 place-items-center text-muted-foreground group-aria-selected/command-item:text-fg">
        <Icon aria-hidden="true" className="size-3.5" />
      </span>
      <span className="truncate">{label}</span>
    </span>
  );
}

/**
 * The Profiles palette view.
 *
 * Switching happens here because it is the default read — "which exist, which is
 * current, switch where". Everything that mutates a profile hands off to the
 * canonical dialogs instead, so this view owns no plan, no revision, and no
 * mutation state of its own (ADR-016).
 */
export function useProfilesPaletteView({
  query,
  onDismiss,
}: UseProfilesPaletteViewInput): ProfilesPaletteViewContent {
  const locale = useLocale();
  const profiles = useProfiles();
  const view = useActiveProfileView();
  const switchProfile = useSwitchProfile();

  const all = profiles.data ?? [];
  const currentName = view.kind === "profile" ? view.profile : "";
  const catalogReady = !profiles.isLoading && !profiles.isError;
  const manageable = catalogReady;
  const active = catalogReady
    ? toProfileRows(activeProfiles(all), currentName).filter(row => matches(row, query))
    : [];
  const archived = manageable
    ? toProfileRows(archivedProfiles(all), currentName).filter(row => matches(row, query))
    : [];
  const showActions = query.trim() === "";

  const rows: ProfilesPaletteViewRow[] = [
    ...active.map(row => ({
      value: `profile:${row.name}`,
      testId: `os-palette-profile-${row.name}`,
      node: rowNode(row, row.current ? m.profiles_current({}, { locale }) : undefined),
      disabled: !manageable || row.disabledReason !== "",
      onSelect: () => {
        if (!manageable || row.disabledReason !== "") return;
        onDismiss();
        switchProfile.mutate({ kind: "profile", profile: row.name });
      },
    })),
    ...archived.map(row => ({
      value: `archived:${row.name}`,
      testId: `os-palette-profile-${row.name}`,
      node: rowNode(row),
      onSelect: () => {
        onDismiss();
        openProfileDialog({ flow: "unarchive", profile: row.name });
      },
    })),
    ...(showActions && manageable
      ? [
          {
            value: "action:create",
            testId: "os-palette-profile-create",
            node: actionNode(Plus, m.profiles_create_profile_2({}, { locale })),
            onSelect: () => {
              onDismiss();
              openProfileDialog({ flow: "create" });
            },
          },
        ]
      : []),
    ...(showActions
      ? [
          {
            value: "action:aggregate",
            testId: "os-palette-profile-aggregate",
            node: actionNode(Layers, m.profiles_show_all_profiles({}, { locale })),
            onSelect: () => {
              onDismiss();
              switchProfile.mutate({ kind: "aggregate" });
            },
          },
        ]
      : []),
  ];

  return {
    rows,
    header: null,
    empty: profiles.isLoading ? (
      <SkeletonRegion label={m.profiles_loading_profiles({}, { locale })}>
        <ItemSkeleton className="py-1.5" count={4} description={false} size="xs" />
      </SkeletonRegion>
    ) : profiles.error instanceof Error ? (
      <span className="flex flex-col items-center gap-2">
        <span role="alert">{profiles.error.message}</span>
        <Button onClick={() => void profiles.refetch()} size="sm" type="button" variant="ghost">
          {m.profiles_retry({}, { locale })}
        </Button>
      </span>
    ) : (
      <span>{m.profiles_no_profiles_match({ query: query.trim() }, { locale })}</span>
    ),
    awaitingRows: profiles.isLoading,
    note: null,
    backHint: shell_commands_back({}, { locale }),
    resetKey: `${currentName}|${all.length}|${archived.length}|${profiles.status}`,
    onEmptyQueryBackspace: () => false,
  };
}
