import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Checkbox,
  CommandSelect,
  HelpTip,
  isImeKey,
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
import { normalizeLabelDraftKey, UNGROUPED_LABEL_GROUP_ID } from "../../lib/session-labels-model";
import type { SessionPayload } from "../../types";
import { SessionLabelFields } from "./session-label-fields";
import {
  type SessionLabelPickerModel,
  SessionLabelPickerAlerts,
} from "./session-label-picker-alerts";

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
  computerName: providedComputerName,
  profileName,
  anchorElement,
  fallbackAnchorElement,
  side = "right",
  align = "start",
  onOpenChange,
  onManageLabels,
  onApplied,
}: SessionLabelPickerProps) {
  const locale = useLocale();
  const computerName = providedComputerName ?? m.session_labels_this_computer({}, { locale });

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
        aria-label={m.session_labels_labels_2({}, { locale })}
        data-testid="session-label-picker"
      >
        <div className="flex min-w-0 items-center justify-between gap-3 px-3 pt-3 pb-2 text-small-body">
          <div className="flex min-w-0 items-center gap-1">
            <strong className="truncate font-medium">
              {picker.bulk
                ? m.session_labels_length_top_level_sessions({ length: targets.length }, { locale })
                : getSessionDisplayTitle(picker.first, undefined, locale)}
            </strong>
            {picker.bulk ? (
              <HelpTip
                label={m.session_labels_about_bulk_label_changes({}, { locale })}
                side="bottom"
              >
                {m.session_labels_in_a_single_selection_group_your_choice_replaces({}, { locale })}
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
            {skippedCount}{" "}
            {skippedCount === 1
              ? m.session_labels_child_skipped({}, { locale })
              : m.session_labels_children_skipped({}, { locale })}
          </p>
        ) : null}

        {picker.mixedOwners ? (
          <div className="p-3 text-small-body text-subtle" role="alert">
            {m.session_labels_select_sessions_from_one_computer_and_profile_to({}, { locale })}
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
                {m.session_labels_cancel({}, { locale })}
              </Button>
              <Button type="submit" disabled={picker.mutations.isPending}>
                {m.session_labels_create_and_apply({}, { locale })}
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

function handlePickerSearchEnter(event: React.KeyboardEvent, picker: SessionLabelPickerModel) {
  if (event.key !== "Enter" || isImeKey(event)) return;
  // The search ignores accents, but `Revisão` and `Revisao` are two labels: the typed one wins.
  const typed = normalizeLabelDraftKey(picker.query);
  const top =
    picker.visibleLabels.find(
      label => !label.archived && normalizeLabelDraftKey(label.name) === typed
    ) ?? picker.visibleLabels[0];
  if (top && (!top.archived || picker.allSelected(top.id))) {
    event.preventDefault();
    picker.handleToggle([{ label: top, add: !picker.allSelected(top.id) }]);
  } else if (picker.canQuickCreate && picker.query.trim()) {
    event.preventDefault();
    picker.beginQuickCreate();
  }
}

function SessionLabelPickerGroupSection({
  picker,
  section,
}: {
  picker: SessionLabelPickerModel;
  section: SessionLabelPickerModel["groupedSections"][number];
}) {
  const locale = useLocale();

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
        <span className="text-eyebrow text-subtle">{m.session_labels_some({}, { locale })}</span>
      ) : null}
      {label.archived ? (
        <span className="text-eyebrow text-subtle">
          {m.session_labels_archived({}, { locale })}
        </span>
      ) : null}
    </label>
  ));

  return (
    <section className="border-t border-line-soft py-1 first:border-t-0">
      {picker.catalog.groups.length > 0 ? (
        <div className="flex min-h-7 items-center gap-2 px-2 text-eyebrow text-subtle">
          <span className="min-w-0 truncate font-medium text-fg-2">{section.name}</span>
          {section.isGroup
            ? section.mode === "single"
              ? m.session_labels_single({}, { locale })
              : m.session_labels_multiple({}, { locale })
            : null}
          {isSingle && selectedInGroup.length > 0 ? (
            <Button
              size="xs"
              variant="quiet"
              className="ml-auto"
              aria-label={m.session_labels_clear_name({ name: section.name }, { locale })}
              disabled={picker.mutations.isPending}
              onClick={() =>
                picker.handleToggle(selectedInGroup.map(label => ({ label, add: false })))
              }
            >
              {m.session_labels_clear({}, { locale })}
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
  const locale = useLocale();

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
            {picker.query.trim()
              ? m.session_labels_create_value({ value: picker.query.trim() }, { locale })
              : m.session_labels_new_label({}, { locale })}
          </span>
        </Button>
      ) : null}
      {picker.bulk ? (
        <>
          {picker.replacedSingleGroups.length > 0 ? (
            <p role="status" className="px-2 py-1 text-eyebrow text-muted-foreground wrap-anywhere">
              {m.session_labels_replaces_current_labels_in({}, { locale })}{" "}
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
            {m.session_labels_apply_to({}, { locale })} {targetCount}{" "}
            {m.session_labels_sessions({}, { locale })}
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
          {m.session_labels_manage_labels({}, { locale })}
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
  const locale = useLocale();

  return (
    <>
      <div className="px-2 pb-2">
        <SearchInput
          ref={picker.searchRef}
          containerClassName="w-full"
          aria-label={m.session_labels_search_labels_2({}, { locale })}
          placeholder={m.session_labels_search_labels({}, { locale })}
          value={picker.query}
          onChange={picker.setQuery}
          onKeyDown={event => handlePickerSearchEnter(event, picker)}
        />
      </div>

      <SessionLabelPickerAlerts picker={picker} />

      {picker.catalog.error && !picker.catalog.unsupported ? (
        <div className="flex flex-col items-start gap-2 px-3 py-3 text-small-body text-destructive">
          <p role="alert">{m.session_labels_couldnt_load_labels({}, { locale })}</p>
          <Button size="sm" variant="outline" onClick={() => void picker.catalog.refetch()}>
            {m.session_labels_retry({}, { locale })}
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
              {picker.query
                ? m.session_labels_no_labels_found({}, { locale })
                : m.session_labels_no_labels_yet({}, { locale })}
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
