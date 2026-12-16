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
          aria-label="Computer"
          value={vm.selectedComputer}
          disabled={vm.catalog.isEditing}
          onChange={event => vm.selectOwnerComputer(event.target.value)}
        >
          <option value={LOCAL_COMPUTER_ID}>This computer</option>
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
          aria-label="Profile"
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

        <HelpTip label="Where labels are available" side="bottom">
          Labels are shared across projects in this profile. Each computer has its own labels.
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
              New group
            </Button>
            <Button
              disabled={vm.stale || vm.catalog.isEditing}
              onClick={() => vm.openCreateLabel(null)}
            >
              <Plus />
              New label
            </Button>
          </div>
        ) : null}
      </div>

      {showOfflineBanner ? (
        <div
          role="status"
          className="rounded-md bg-surface-2 px-3 py-2 text-small-body text-subtle"
        >
          {vm.computerName} is offline. Showing saved labels as read-only.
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
  if (vm.catalog.unsupported) {
    return (
      <Empty
        icon={Tag}
        title="Labels aren’t available on this computer"
        description="Update this computer’s daemon to manage session labels."
        fill={false}
      />
    );
  }
  if (denied) {
    return (
      <Empty
        icon={Tag}
        title="You can’t manage labels for this profile"
        description="Ask an operator with profile access to edit these labels."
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
      title="Couldn’t load labels"
      description={vm.catalog.error instanceof Error ? vm.catalog.error.message : undefined}
      fill={false}
      action={
        <Button variant="outline" onClick={() => void vm.handleReload()}>
          Retry
        </Button>
      }
    />
  );
}

function SessionLabelSettingsNotices({ vm }: { vm: SessionLabelSettingsVm }) {
  return (
    <>
      {vm.activeCount >= SESSION_LABEL_MAX_ACTIVE && !vm.archivedView ? (
        <div className="flex flex-col gap-2 text-small-body text-muted-foreground">
          <Progress
            aria-label={`${vm.activeCount} active labels`}
            value={Math.min(100, vm.activeCount)}
          />
          {vm.activeCount} of {SESSION_LABEL_MAX_ACTIVE} active labels. Archive a label to add
          another.
        </div>
      ) : null}

      {vm.stale ? (
        <div role="alert" className="flex items-center gap-3 text-small-body">
          Labels changed in another window. Reload before editing.
          <Button variant="outline" size="sm" onClick={() => void vm.handleReload()}>
            Reload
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
  if (hasSettingsBodyUnavailableState(vm, denied)) {
    return <SessionLabelSettingsUnavailable denied={denied} vm={vm} />;
  }

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <ToggleGroup
          aria-label="Show labels"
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
          <ToggleGroupItem value="active">Active</ToggleGroupItem>
          <ToggleGroupItem value="archived">Archived</ToggleGroupItem>
        </ToggleGroup>
        <SearchInput
          id="catalog-search"
          aria-label="Search labels"
          value={vm.query}
          onChange={vm.setQuery}
          placeholder="Search labels…"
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
