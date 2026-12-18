import {
  Button,
  Checkbox,
  CommandSelect,
  HelpTip,
  Pill,
  PopoverContent,
  RadioGroup,
  RadioGroupItem,
  SearchInput,
  cn,
} from "@compozy/ui";
import { Check, Plus, Settings2 } from "@compozy/ui/icons";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useLivePopoverAnchor } from "../../hooks/use-live-popover-anchor";
import { useSessionLabelPicker } from "../../hooks/use-session-label-picker";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import { LABEL_OPTION_ROW_CLASS } from "../../lib/session-label-ui";
import { UNGROUPED_LABEL_GROUP_ID } from "../../lib/session-labels-model";
import type { SessionPayload } from "../../types";
import { SessionLabelFields } from "./session-label-fields";

export interface SessionLabelPickerProps {
  /** Explicitly selected eligible root sessions (1 for single picker, >1 for bulk). */
  targets: readonly SessionPayload[];
  /** Number of non-root/descendant rows skipped in a bulk selection. */
  skippedCount?: number;
  computerId?: ComputerId;
  computerName?: string;
  profileName?: string;
  anchorElement?: () => HTMLElement | null;
  fallbackAnchorElement?: () => HTMLElement | null;
  side?: "right" | "bottom" | "left" | "top";
  align?: "start" | "center" | "end";
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onManageLabels?: (owner: { computerId: ComputerId; profile: string }) => void;
  onApplied?: (message: string) => void;
}

/**
 * Shared root & bulk label assignment popover (`_uiux.md` §B, §C).
 * Unmounts its body when closed so transient search/draft/retry state resets cleanly without effects.
 */
export function SessionLabelPicker(props: SessionLabelPickerProps) {
  if (!props.open || props.targets.length === 0) return null;
  const resetKey = props.targets.map(target => target.id).join(",");
  return <SessionLabelPickerBody key={resetKey} {...props} />;
}

function SessionLabelPickerBody({
  targets,
  skippedCount = 0,
  computerId = LOCAL_COMPUTER_ID,
  computerName = "This computer",
  profileName,
  anchorElement,
  fallbackAnchorElement,
  side = "right",
  align = "start",
  onOpenChange,
  onManageLabels,
  onApplied,
}: SessionLabelPickerProps) {
  const picker = useSessionLabelPicker({
    targets,
    computerId,
    profileName,
    anchorElement,
    fallbackAnchorElement,
    onClose: () => onOpenChange(false),
    onApplied,
  });
  // The row can remount in another section after a label change. Follow it (#2337).
  const liveAnchor = useLivePopoverAnchor(anchorElement, fallbackAnchorElement);

  if (!picker.first) return null;

  return (
    <CommandSelect
      open
      onOpenChange={(nextOpen, details) => {
        if (!nextOpen) {
          onOpenChange(false);
          if (details.reason === "escape-key") {
            requestAnimationFrame(() => {
              const target = picker.resolveFinalFocus();
              if (target) target.focus();
            });
          }
        }
      }}
    >
      <PopoverContent
        anchor={anchorElement ? liveAnchor : undefined}
        finalFocus={picker.resolveFinalFocus}
        initialFocus={() => picker.searchRef.current ?? true}
        side={side}
        align={align}
        sideOffset={8}
        className="flex max-h-[min(35rem,90dvh,var(--available-height))] w-[min(21rem,calc(100vw-1rem))] flex-col gap-0 overflow-hidden p-0"
        aria-label="Labels"
        data-testid="session-label-picker"
      >
        <div className="flex min-w-0 items-center justify-between gap-3 px-3 pt-3 pb-2 text-small-body">
          <div className="flex min-w-0 items-center gap-1">
            <strong className="truncate font-medium">
              {picker.bulk
                ? `${targets.length} top-level sessions`
                : getSessionDisplayTitle(picker.first)}
            </strong>
            {picker.bulk ? (
              <HelpTip label="About bulk label changes" side="bottom">
                In a single-selection group, your choice replaces the current label on each session.
                Other groups keep their labels.
              </HelpTip>
            ) : null}
          </div>
          <span className="shrink-0 text-eyebrow text-subtle">
            {computerName} · {picker.resolvedProfile}
          </span>
        </div>

        {picker.bulk && skippedCount > 0 ? (
          <p
            className="px-3 pb-2 text-eyebrow text-subtle"
            data-testid="session-label-picker-skipped"
          >
            {skippedCount} {skippedCount === 1 ? "child skipped" : "children skipped"}
          </p>
        ) : null}

        {picker.mixedOwners ? (
          <div className="p-3 text-small-body text-subtle" role="alert">
            Select sessions from one computer and profile to edit labels together.
          </div>
        ) : picker.draft ? (
          <form
            className="min-h-0 overflow-auto p-4 pt-2"
            onSubmit={event => {
              event.preventDefault();
              void picker.handleQuickCreate();
            }}
          >
            <SessionLabelFields
              draft={picker.draft}
              groups={picker.catalog.groups}
              disabled={picker.mutations.isPending}
              onChange={next => {
                picker.setDraft(next);
                picker.setDraftError("");
              }}
            />
            {picker.draftError ? (
              <p className="mt-3 text-small-body text-destructive" role="alert">
                {picker.draftError}
              </p>
            ) : null}
            <div className="mt-4 flex justify-end gap-2">
              <Button
                type="button"
                variant="quiet"
                disabled={picker.mutations.isPending}
                onClick={() => picker.setDraft(null)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={picker.mutations.isPending}>
                Create and apply
              </Button>
            </div>
          </form>
        ) : (
          <SessionLabelPickerList
            picker={picker}
            targetCount={targets.length}
            onClose={() => onOpenChange(false)}
            onManageLabels={onManageLabels}
          />
        )}
        <span aria-live="polite" className="sr-only">
          {picker.announcement}
        </span>
      </PopoverContent>
    </CommandSelect>
  );
}

type SessionLabelPickerModel = ReturnType<typeof useSessionLabelPicker>;

function handlePickerSearchEnter(event: React.KeyboardEvent, picker: SessionLabelPickerModel) {
  if (event.key !== "Enter") return;
  const top = picker.visibleLabels[0];
  if (top && (!top.archived || picker.allSelected(top.id))) {
    event.preventDefault();
    picker.handleToggle([{ label: top, add: !picker.allSelected(top.id) }]);
  } else if (picker.canQuickCreate && picker.query.trim()) {
    event.preventDefault();
    picker.beginQuickCreate();
  }
}

function SessionLabelPickerAlerts({ picker }: { picker: SessionLabelPickerModel }) {
  return (
    <>
      {picker.applyFailure ? (
        <div
          role="alert"
          data-testid="session-label-picker-failure"
          className="mx-2 mb-2 flex items-center gap-2 rounded-md bg-surface-2 p-2 text-eyebrow"
        >
          <span className="min-w-0 flex-1">{picker.applyFailure.message}</span>
          {picker.applyFailure.retryPatch ? (
            <Button
              size="sm"
              variant="outline"
              disabled={picker.mutations.isPending}
              onClick={() =>
                void picker.applySingleChange(
                  picker.applyFailure!.retryPatch!,
                  picker.applyFailure!.retryCatalogRevision,
                  { refetchBeforeApply: true }
                )
              }
            >
              Retry
            </Button>
          ) : null}
        </div>
      ) : null}

      {picker.bulkFailures.length > 0 ? (
        <div
          role="alert"
          data-testid="session-label-picker-bulk-failures"
          className="mx-2 mb-2 flex flex-col gap-2 rounded-md bg-surface-2 p-2.5 text-eyebrow"
        >
          <p className="font-medium text-fg">
            Couldn’t update {picker.bulkFailures.length}{" "}
            {picker.bulkFailures.length === 1 ? "session" : "sessions"}:
          </p>
          <ul className="space-y-1 text-subtle">
            {picker.bulkFailures.map(failure => (
              <li key={failure.sessionId} className="truncate">
                {failure.sessionTitle}: {failure.message}
              </li>
            ))}
          </ul>
          <div className="flex justify-end">
            <Button
              size="sm"
              variant="outline"
              disabled={picker.mutations.isPending}
              onClick={() =>
                void picker.handleApplyBulk(
                  picker.bulkFailures.map(f => f.sessionId),
                  picker.bulkRetryChanges
                )
              }
            >
              Retry failed ({picker.bulkFailures.length})
            </Button>
          </div>
        </div>
      ) : null}
    </>
  );
}

function SessionLabelPickerGroupSection({
  picker,
  section,
}: {
  picker: SessionLabelPickerModel;
  section: SessionLabelPickerModel["groupedSections"][number];
}) {
  const items = picker.visibleLabels.filter(
    label => (label.group_id ?? UNGROUPED_LABEL_GROUP_ID) === section.id
  );
  if (items.length === 0) return null;
  const selectedInGroup = picker.allLabels.filter(
    label =>
      (label.group_id ?? UNGROUPED_LABEL_GROUP_ID) === section.id &&
      picker.memberCount(label.id) > 0
  );
  const isSingle = section.isGroup && section.mode === "single";

  const choices = items.map(label => (
    <label
      key={label.id}
      className={LABEL_OPTION_ROW_CLASS}
      title={label.name}
      onKeyDown={event => {
        if (event.key !== "Enter" || (label.archived && !picker.allSelected(label.id))) {
          return;
        }
        event.preventDefault();
        picker.handleToggle([{ label, add: isSingle || !picker.allSelected(label.id) }]);
      }}
    >
      {isSingle ? (
        <RadioGroupItem value={label.id} disabled={label.archived || picker.mutations.isPending} />
      ) : (
        <Checkbox
          checked={picker.allSelected(label.id)}
          indeterminate={picker.someSelected(label.id)}
          disabled={picker.mutations.isPending || (label.archived && picker.someSelected(label.id))}
          onCheckedChange={checked => picker.handleToggle([{ label, add: checked === true }])}
        />
      )}
      <Pill.Dot color={label.color} />
      <span className="min-w-0 flex-1 truncate">{label.name}</span>
      {picker.someSelected(label.id) ? (
        <span className="text-eyebrow text-subtle">Some</span>
      ) : null}
      {label.archived ? <span className="text-eyebrow text-subtle">Archived</span> : null}
    </label>
  ));

  return (
    <section className="border-t border-line-soft py-1 first:border-t-0">
      {picker.catalog.groups.length > 0 ? (
        <div className="flex min-h-7 items-center gap-2 px-2 text-eyebrow text-subtle">
          <span className="min-w-0 truncate font-medium text-fg-2">{section.name}</span>
          {section.isGroup ? (section.mode === "single" ? "Single" : "Multiple") : null}
          {isSingle && selectedInGroup.length > 0 ? (
            <Button
              size="xs"
              variant="quiet"
              className="ml-auto"
              aria-label={`Clear ${section.name}`}
              disabled={picker.mutations.isPending}
              onClick={() =>
                picker.handleToggle(selectedInGroup.map(label => ({ label, add: false })))
              }
            >
              Clear
            </Button>
          ) : null}
        </div>
      ) : null}
      {isSingle ? (
        <RadioGroup
          className="gap-0"
          aria-label={section.name}
          value={selectedInGroup.find(label => picker.allSelected(label.id))?.id ?? ""}
          onValueChange={selectedId => {
            const label = items.find(item => item.id === selectedId);
            if (label) picker.handleToggle([{ label, add: true }]);
          }}
        >
          {choices}
        </RadioGroup>
      ) : (
        choices
      )}
    </section>
  );
}

function SessionLabelPickerFooter({
  picker,
  targetCount,
  onClose,
  onManageLabels,
}: {
  picker: SessionLabelPickerModel;
  targetCount: number;
  onClose: () => void;
  onManageLabels?: (owner: { computerId: ComputerId; profile: string }) => void;
}) {
  return (
    <div className="flex flex-col gap-1 border-t border-line p-1.5">
      {picker.canQuickCreate ? (
        <Button
          variant="quiet"
          size="sm"
          className="justify-start gap-2"
          disabled={picker.mutations.isPending}
          onClick={picker.beginQuickCreate}
        >
          <Plus />
          <span className="truncate">
            {picker.query.trim() ? `Create “${picker.query.trim()}”` : "New label"}
          </span>
        </Button>
      ) : null}
      {picker.bulk ? (
        <>
          {picker.replacedSingleGroups.length > 0 ? (
            <p role="status" className="px-2 py-1 text-eyebrow text-muted-foreground wrap-anywhere">
              Replaces current labels in{" "}
              {picker.replacedSingleGroups.map(group => group.name).join(", ")}.
            </p>
          ) : null}
          <Button
            disabled={
              picker.pendingChanges.length === 0 ||
              picker.bulkFailures.length > 0 ||
              picker.mutations.isPending
            }
            onClick={() => void picker.handleApplyBulk()}
          >
            <Check />
            Apply to {targetCount} sessions
          </Button>
        </>
      ) : onManageLabels ? (
        <Button
          variant="quiet"
          size="sm"
          className="justify-start gap-2 text-subtle"
          onClick={() => {
            onClose();
            onManageLabels({
              computerId: picker.resolvedComputer,
              profile: picker.resolvedProfile,
            });
          }}
        >
          <Settings2 />
          Manage labels
        </Button>
      ) : null}
    </div>
  );
}

function SessionLabelPickerList({
  picker,
  targetCount,
  onClose,
  onManageLabels,
}: {
  picker: SessionLabelPickerModel;
  targetCount: number;
  onClose: () => void;
  onManageLabels?: (owner: { computerId: ComputerId; profile: string }) => void;
}) {
  return (
    <>
      <div className="px-2 pb-2">
        <SearchInput
          ref={picker.searchRef}
          containerClassName="w-full"
          aria-label="Search labels"
          placeholder="Search labels…"
          value={picker.query}
          onChange={picker.setQuery}
          onKeyDown={event => handlePickerSearchEnter(event, picker)}
        />
      </div>

      <SessionLabelPickerAlerts picker={picker} />

      {picker.catalog.error && !picker.catalog.unsupported ? (
        <div className="flex flex-col items-start gap-2 px-3 py-3 text-small-body text-destructive">
          <p role="alert">Couldn’t load labels.</p>
          <Button size="sm" variant="outline" onClick={() => void picker.catalog.refetch()}>
            Retry
          </Button>
        </div>
      ) : (
        <div
          inert={picker.bulkFailures.length > 0}
          className={cn(
            "min-h-0 overflow-y-auto px-2",
            picker.bulkFailures.length > 0 && "opacity-60"
          )}
        >
          {picker.groupedSections.map(section => (
            <SessionLabelPickerGroupSection key={section.id} picker={picker} section={section} />
          ))}
          {!picker.catalog.isLoading && picker.visibleLabels.length === 0 ? (
            <p className="px-2 py-4 text-small-body text-subtle">
              {picker.query ? "No labels found." : "No labels yet."}
            </p>
          ) : null}
        </div>
      )}

      <SessionLabelPickerFooter
        onClose={onClose}
        onManageLabels={onManageLabels}
        picker={picker}
        targetCount={targetCount}
      />
    </>
  );
}
