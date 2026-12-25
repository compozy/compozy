import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef } from "react";
import {
  Button,
  Empty,
  HelpTip,
  NativeSelect,
  Progress,
  SearchInput,
  ToggleGroup,
  ToggleGroupItem,
} from "@compozy/ui";
import { Layers, Plus, Tag } from "@compozy/ui/icons";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";
import { SettingsGroupSkeleton } from "@/systems/settings/components/settings-page-skeleton";

import { useSessionLabelSettings } from "../../hooks/use-session-label-settings";
import {
  SESSION_LABEL_MAX_ACTIVE,
  type SessionLabelGroupPayload,
} from "../../lib/session-labels-types";
import { SessionLabelSettingsEditor } from "./session-label-settings-editor";
import { SessionLabelSettingsListArea } from "./session-label-settings-list-area";

export interface SessionLabelSettingsProps {
  /** Initial owner computer requested via deep link (`?computer=...`) or Manage labels. */
  initialComputerId?: ComputerId;
  /** Initial owner profile requested via deep link (`?profile=...`) or Manage labels. */
  initialProfile?: string;
  /** Optional handler to navigate to a conflicting session when resolving Single conflicts. */
  onOpenSession?: (sessionId: string, owner: { computerId: ComputerId; profile: string }) => void;
}

/**
 * Dedicated Settings → Labels manager (`_uiux.md` §A, `US-003`).
 * Edits one owning `(computer, profile)` catalog with immediate guarded writes.
 */
export function SessionLabelSettings({
  initialComputerId,
  initialProfile,
  onOpenSession,
}: SessionLabelSettingsProps) {
  const ownerKey = `${initialComputerId ?? ""}\0${initialProfile ?? ""}`;
  return (
    <SessionLabelSettingsContent
      key={ownerKey}
      initialComputerId={initialComputerId}
      initialProfile={initialProfile}
      onOpenSession={onOpenSession}
    />
  );
}

function SessionLabelSettingsContent({
  initialComputerId,
  initialProfile,
  onOpenSession,
}: SessionLabelSettingsProps) {
  const locale = useLocale();

  const vm = useSessionLabelSettings({ initialComputerId, initialProfile });
  const sections: Array<SessionLabelGroupPayload | null> = [...vm.catalog.groups, null];
  const selectedRemote = vm.remoteComputers.find(computer => computer.id === vm.selectedComputer);
  const denied = vm.denied;
  const showOfflineBanner = vm.isRemoteOffline && !denied;
  const effectiveReadonly = vm.readonly;
  const isCatalogLoading = vm.pendingOwnerProfile || vm.catalog.isLoading;

  const wasUnavailableRef = useRef<{ computerId: ComputerId; unavailable: boolean }>({
    computerId: vm.selectedComputer,
    unavailable: showOfflineBanner || denied,
  });
  const refetchCatalog = vm.catalog.refetch;
  useEffect(() => {
    const unavailable = showOfflineBanner || denied;
    const prev = wasUnavailableRef.current;
    if (
      prev.computerId === vm.selectedComputer &&
      prev.unavailable &&
      !unavailable &&
      vm.selectedComputer !== LOCAL_COMPUTER_ID
    ) {
      void refetchCatalog();
    }
    wasUnavailableRef.current = { computerId: vm.selectedComputer, unavailable };
  }, [denied, refetchCatalog, showOfflineBanner, vm.selectedComputer]);

  return (
    <SettingsPageFrame slug="labels" width="form">
      <div className="flex flex-wrap items-center gap-2" data-testid="session-label-settings-owner">
        <NativeSelect
          aria-label={m.session_labels_computer({}, { locale })}
          value={vm.selectedComputer}
          disabled={vm.catalog.isEditing}
          onChange={event => vm.selectOwnerComputer(event.target.value)}
        >
          <option value={LOCAL_COMPUTER_ID}>
            {m.session_labels_this_computer({}, { locale })}
          </option>
          {vm.selectedComputer !== LOCAL_COMPUTER_ID && !selectedRemote ? (
            <option value={vm.selectedComputer}>{vm.computerName}</option>
          ) : null}
          {vm.remoteComputers.map(computer => (
            <option key={computer.id} value={computer.id}>
              {computer.name}
            </option>
          ))}
        </NativeSelect>

        <NativeSelect
          aria-label={m.session_labels_profile({}, { locale })}
          value={vm.selectedProfile}
          disabled={vm.catalog.isEditing}
          onChange={event => vm.selectOwnerProfile(event.target.value)}
        >
          {vm.profileChoices.map(profile => (
            <option key={profile} value={profile}>
              {profile}
            </option>
          ))}
        </NativeSelect>

        <HelpTip label={m.session_labels_where_labels_are_available({}, { locale })} side="bottom">
          {m.session_labels_labels_are_shared_across_projects_in_this_profile({}, { locale })}
        </HelpTip>

        {!effectiveReadonly && !vm.catalog.error && !isCatalogLoading ? (
          <div className="ml-auto flex items-center gap-2">
            <Button
              variant="outline"
              disabled={vm.stale || vm.catalog.isEditing}
              onClick={() => {
                vm.setError("");
                vm.setConflict(null);
                vm.setDraft({ kind: "group", value: { name: "", mode: "single" } });
              }}
            >
              <Layers />
              {m.session_labels_new_group({}, { locale })}
            </Button>
            <Button
              disabled={vm.stale || vm.catalog.isEditing}
              onClick={() => vm.openCreateLabel(null)}
            >
              <Plus />
              {m.session_labels_new_label({}, { locale })}
            </Button>
          </div>
        ) : null}
      </div>

      {showOfflineBanner ? (
        <div
          role="status"
          className="rounded-md bg-surface-2 px-3 py-2 text-small-body text-subtle"
        >
          {vm.computerName}{" "}
          {m.session_labels_is_offline_showing_saved_labels_as_read_only({}, { locale })}
        </div>
      ) : null}

      <SessionLabelSettingsBody
        vm={vm}
        sections={sections}
        denied={denied}
        effectiveReadonly={effectiveReadonly}
        onOpenSession={onOpenSession}
      />
    </SettingsPageFrame>
  );
}

type SessionLabelSettingsVm = ReturnType<typeof useSessionLabelSettings>;

function hasSettingsBodyUnavailableState(vm: SessionLabelSettingsVm, denied: boolean) {
  return (
    vm.catalog.unsupported ||
    denied ||
    vm.pendingOwnerProfile ||
    vm.catalog.isLoading ||
    Boolean(vm.catalog.error && !vm.isRemoteOffline)
  );
}

function SessionLabelSettingsUnavailable({
  vm,
  denied,
}: {
  vm: SessionLabelSettingsVm;
  denied: boolean;
}) {
  const locale = useLocale();

  if (vm.catalog.unsupported) {
    return (
      <Empty
        icon={Tag}
        title={m.session_labels_labels_arent_available_on_this_computer({}, { locale })}
        description={m.session_labels_update_this_computers_daemon_to_manage_session_labels(
          {},
          { locale }
        )}
        fill={false}
      />
    );
  }
  if (denied) {
    return (
      <Empty
        icon={Tag}
        title={m.session_labels_you_cant_manage_labels_for_this_profile({}, { locale })}
        description={m.session_labels_ask_an_operator_with_profile_access_to_edit({}, { locale })}
        fill={false}
      />
    );
  }
  if (vm.pendingOwnerProfile || vm.catalog.isLoading) {
    return (
      <div aria-busy="true" className="grid gap-4">
        <SettingsGroupSkeleton
          action
          rows={[
            { id: "a", control: "button" },
            { id: "b", control: "button" },
            { id: "c", control: "button" },
          ]}
        />
        <SettingsGroupSkeleton
          action
          rows={[
            { id: "d", control: "button" },
            { id: "e", control: "button" },
          ]}
        />
      </div>
    );
  }
  return (
    <Empty
      icon={Tag}
      title={m.session_labels_couldnt_load_labels_2({}, { locale })}
      description={vm.catalog.error instanceof Error ? vm.catalog.error.message : undefined}
      fill={false}
      action={
        <Button variant="outline" onClick={() => void vm.handleReload()}>
          {m.session_labels_retry({}, { locale })}
        </Button>
      }
    />
  );
}

function SessionLabelSettingsNotices({ vm }: { vm: SessionLabelSettingsVm }) {
  const locale = useLocale();

  return (
    <>
      {vm.activeCount >= SESSION_LABEL_MAX_ACTIVE && !vm.archivedView ? (
        <div className="flex flex-col gap-2 text-small-body text-muted-foreground">
          <Progress
            aria-label={m.session_labels_active_count_active_labels(
              { active_count: vm.activeCount },
              { locale }
            )}
            value={Math.min(100, vm.activeCount)}
          />
          {vm.activeCount} {m.session_labels_of({}, { locale })} {SESSION_LABEL_MAX_ACTIVE}{" "}
          {m.session_labels_active_labels_archive_a_label_to_add_another({}, { locale })}
        </div>
      ) : null}

      {vm.stale ? (
        <div role="alert" className="flex items-center gap-3 text-small-body">
          {m.session_labels_labels_changed_in_another_window_reload_before_editing({}, { locale })}
          <Button variant="outline" size="sm" onClick={() => void vm.handleReload()}>
            {m.session_labels_reload({}, { locale })}
          </Button>
        </div>
      ) : null}

      {vm.error && !vm.draft && !vm.stale ? (
        <p role="alert" className="text-small-body text-destructive">
          {vm.error}
        </p>
      ) : null}
    </>
  );
}

function SessionLabelSettingsBody({
  vm,
  sections,
  denied,
  effectiveReadonly,
  onOpenSession,
}: {
  vm: SessionLabelSettingsVm;
  sections: readonly (SessionLabelGroupPayload | null)[];
  denied: boolean;
  effectiveReadonly: boolean;
  onOpenSession?: (sessionId: string, owner: { computerId: ComputerId; profile: string }) => void;
}) {
  const locale = useLocale();

  if (hasSettingsBodyUnavailableState(vm, denied)) {
    return <SessionLabelSettingsUnavailable denied={denied} vm={vm} />;
  }

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <ToggleGroup
          aria-label={m.session_labels_show_labels({}, { locale })}
          value={[vm.archivedView ? "archived" : "active"]}
          multiple={false}
          onValueChange={values => {
            if (values.length > 0) {
              vm.setArchivedView(values[0] === "archived");
              vm.setQuery("");
              vm.setError("");
              vm.setConflict(null);
            }
          }}
        >
          <ToggleGroupItem value="active">
            {m.session_labels_active({}, { locale })}
          </ToggleGroupItem>
          <ToggleGroupItem value="archived">
            {m.session_labels_archived({}, { locale })}
          </ToggleGroupItem>
        </ToggleGroup>
        <SearchInput
          id="catalog-search"
          aria-label={m.session_labels_search_labels_2({}, { locale })}
          value={vm.query}
          onChange={vm.setQuery}
          placeholder={m.session_labels_search_labels({}, { locale })}
          containerClassName="w-full min-w-0 sm:w-56"
        />
      </div>

      <SessionLabelSettingsNotices vm={vm} />

      <SessionLabelSettingsListArea
        vm={vm}
        sections={sections}
        effectiveReadonly={effectiveReadonly}
      />

      <SessionLabelSettingsEditor
        draft={vm.draft}
        groups={vm.catalog.groups}
        labels={[...vm.catalog.labels, ...vm.catalog.archivedLabels]}
        computerName={vm.computerName}
        profileName={vm.selectedProfile}
        readonly={effectiveReadonly}
        saving={vm.catalog.isEditing}
        stale={vm.stale}
        error={vm.error}
        conflict={vm.conflict}
        onChangeDraft={next => {
          vm.setDraft(next);
          vm.setError("");
          vm.setConflict(null);
        }}
        onSubmit={() => void vm.handleSubmitDraft()}
        onOpenConflictSession={
          onOpenSession
            ? sessionId =>
                onOpenSession(sessionId, {
                  computerId: vm.selectedComputer,
                  profile: vm.selectedProfile,
                })
            : undefined
        }
      />
    </>
  );
}
