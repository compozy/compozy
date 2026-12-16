import { Button, Empty, cn } from "@compozy/ui";
import { Archive, Tag } from "@compozy/ui/icons";

import { SettingsGroupSkeleton } from "@/systems/settings/components/settings-page-skeleton";

import type { useSessionLabelSettings } from "../../hooks/use-session-label-settings";
import type { SessionLabelGroupPayload } from "../../lib/session-labels-types";
import { SessionLabelSettingsSection } from "./session-label-settings-sections";

type SessionLabelSettingsVm = ReturnType<typeof useSessionLabelSettings>;

function SettingsListAreaEmptyStates({ vm }: { vm: SessionLabelSettingsVm }) {
  if (vm.isArchivedLoading) {
    return (
      <div aria-busy="true" className="grid gap-4">
        <SettingsGroupSkeleton
          rows={[
            { id: "arch-a", control: "button" },
            { id: "arch-b", control: "button" },
            { id: "arch-c", control: "button" },
          ]}
        />
      </div>
    );
  }
  if (vm.archivedError) {
    return (
      <Empty
        fill={false}
        icon={Archive}
        title="Couldn’t load archived labels"
        description={vm.archivedError instanceof Error ? vm.archivedError.message : undefined}
        action={
          <Button variant="outline" onClick={() => void vm.handleRetryArchived()}>
            Retry
          </Button>
        }
      />
    );
  }
  if (
    vm.archivedView &&
    vm.normalizedQuery &&
    vm.displayedLabels.length === 0 &&
    vm.hasUnloadedArchivedPages
  ) {
    return (
      <Empty
        fill={false}
        icon={Archive}
        title="No matches in loaded archived labels"
        description="Load more archived labels to keep searching."
        action={
          <div className="flex flex-wrap items-center justify-center gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={vm.catalog.isFetchingMoreArchived}
              onClick={() => void vm.catalog.fetchMoreArchived()}
            >
              {vm.catalog.isFetchingMoreArchived ? "Loading…" : "Load more archived labels"}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => vm.setQuery("")}>
              Clear search
            </Button>
          </div>
        }
      />
    );
  }
  return (
    <Empty
      fill={false}
      icon={vm.archivedView ? Archive : Tag}
      title={
        vm.normalizedQuery
          ? "No matching labels"
          : vm.archivedView
            ? "No archived labels"
            : "No labels yet"
      }
      action={
        vm.normalizedQuery ? (
          <Button size="sm" variant="outline" onClick={() => vm.setQuery("")}>
            Clear search
          </Button>
        ) : undefined
      }
    />
  );
}

function hasSettingsListEmptyState(vm: SessionLabelSettingsVm) {
  return (
    vm.isArchivedLoading ||
    Boolean(vm.archivedError) ||
    (vm.archivedView &&
      Boolean(vm.normalizedQuery) &&
      vm.displayedLabels.length === 0 &&
      vm.hasUnloadedArchivedPages) ||
    vm.isEmpty
  );
}

export function SessionLabelSettingsListArea({
  vm,
  sections,
  effectiveReadonly,
}: {
  vm: SessionLabelSettingsVm;
  sections: readonly (SessionLabelGroupPayload | null)[];
  effectiveReadonly: boolean;
}) {
  if (hasSettingsListEmptyState(vm)) {
    return <SettingsListAreaEmptyStates vm={vm} />;
  }
  return (
    <div className={cn("flex flex-col gap-4", effectiveReadonly && "opacity-80")}>
      {sections.map((group, index) => {
        const groupKey = group?.id ?? "ungrouped";
        const sectionLabels = vm.displayedLabels.filter(
          label => (label.group_id ?? null) === (group?.id ?? null)
        );
        return (
          <SessionLabelSettingsSection
            key={groupKey}
            group={group}
            groupIndex={index}
            groupCount={vm.catalog.groups.length}
            labels={sectionLabels}
            archivedView={vm.archivedView}
            searching={Boolean(vm.normalizedQuery)}
            readonly={effectiveReadonly}
            saving={vm.catalog.isEditing}
            stale={vm.stale}
            collapsed={vm.foldedSet.has(groupKey)}
            dragItem={vm.dragItem}
            dragOver={vm.dragOver}
            onToggleFold={() => vm.toggleFold(groupKey)}
            onSetDragItem={vm.setDragItem}
            onSetDragOver={vm.setDragOver}
            onCreateLabel={vm.openCreateLabel}
            onEditLabel={label => {
              vm.setError("");
              vm.setConflict(null);
              vm.setDraft({
                kind: "label",
                value: {
                  id: label.id,
                  name: label.name,
                  color: label.color,
                  groupId: label.group_id,
                },
              });
            }}
            onEditGroup={targetGroup => {
              vm.setError("");
              vm.setConflict(null);
              vm.setDraft({
                kind: "group",
                value: {
                  id: targetGroup.id,
                  name: targetGroup.name,
                  mode: targetGroup.mode,
                },
              });
            }}
            onDeleteGroup={targetGroup => {
              vm.setError("");
              vm.setConflict(null);
              vm.setDraft({ kind: "delete", value: targetGroup });
            }}
            onArchiveOrRestoreLabel={label => void vm.handleArchiveOrRestore(label)}
            onStepOrder={(item, delta, groupId) => void vm.handleStepOrder(item, delta, groupId)}
            onDropItem={(item, targetGroupId, beforeId) =>
              void vm.handleDropItem(item, targetGroupId, beforeId)
            }
          />
        );
      })}

      {vm.archivedView && vm.catalog.hasMoreArchived ? (
        <Button
          variant="outline"
          size="sm"
          disabled={vm.catalog.isFetchingMoreArchived}
          onClick={() => void vm.catalog.fetchMoreArchived()}
        >
          {vm.catalog.isFetchingMoreArchived ? "Loading…" : "Load more archived labels"}
        </Button>
      ) : null}
    </div>
  );
}
