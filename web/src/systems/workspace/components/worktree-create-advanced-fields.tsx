import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import {
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
  Field,
  FieldError,
  FieldLabel,
  Input,
} from "@compozy/ui";

import type {
  BranchCandidate,
  WorktreeCreateDialogModel,
} from "../hooks/use-worktree-create-dialog";

export interface WorktreeCreateAdvancedFieldsProps {
  model: WorktreeCreateDialogModel;
  branchPickerOpen: boolean;
  onBranchPickerOpenChange: (open: boolean) => void;
}

/**
 * Branch, base ref, and the existing-branch picker. Branch prefill is derived
 * from the name alone — CompozyOS forces no prefix and exposes no prefix setting
 * (BR-15), so any namespace here is something the user typed.
 */
export function WorktreeCreateAdvancedFields({
  model,
  branchPickerOpen,
  onBranchPickerOpenChange,
}: WorktreeCreateAdvancedFieldsProps) {
  const locale = useLocale();

  const branchId = useId();
  const baseRefId = useId();
  const existingBranchId = useId();
  const { draft, setDraft, fieldError, refusal, isSubmitting, branchCandidates } = model;
  const branchError = fieldError === "branch" && !draft.existingBranch;
  const selectionError = fieldError === "branch" && Boolean(draft.existingBranch);
  const free = branchCandidates.filter(candidate => candidate.heldBy === null);
  const held = branchCandidates.filter(candidate => candidate.heldBy !== null);

  return (
    <div className="@container/branches flex min-w-0 flex-col gap-4">
      <div className="grid gap-4 @md/branches:grid-cols-2">
        <Field>
          <FieldLabel htmlFor={branchId}>{m.workspace_branch({}, { locale })}</FieldLabel>
          <Input
            id={branchId}
            data-testid="worktree-create-branch"
            value={draft.branch}
            disabled={isSubmitting}
            placeholder={model.preview?.branch ?? ""}
            className="font-mono"
            aria-invalid={branchError || undefined}
            aria-describedby={branchError ? `${branchId}-error` : undefined}
            onChange={event => setDraft({ branch: event.target.value })}
          />
          {branchError ? (
            <FieldError id={`${branchId}-error`} data-testid="worktree-create-branch-error">
              {refusal?.message}
            </FieldError>
          ) : null}
        </Field>

        <Field>
          <FieldLabel htmlFor={baseRefId}>{m.workspace_base_ref({}, { locale })}</FieldLabel>
          <Input
            id={baseRefId}
            data-testid="worktree-create-base-ref"
            value={draft.baseRef}
            disabled={isSubmitting}
            className="font-mono"
            aria-describedby={fieldError === "baseRef" ? `${baseRefId}-error` : undefined}
            placeholder="main"
            aria-invalid={fieldError === "baseRef" || undefined}
            onChange={event => setDraft({ baseRef: event.target.value })}
          />
          {fieldError === "baseRef" ? (
            <FieldError id={`${baseRefId}-error`} data-testid="worktree-create-base-ref-error">
              {refusal?.message}
            </FieldError>
          ) : null}
        </Field>
      </div>
      <Field>
        <FieldLabel htmlFor={existingBranchId}>
          {m.workspace_use_existing_branch({}, { locale })}
        </FieldLabel>
        <CommandSelect open={branchPickerOpen} onOpenChange={onBranchPickerOpenChange}>
          <CommandSelectTrigger
            id={existingBranchId}
            fieldLabel={m.workspace_use_existing_branch({}, { locale })}
            data-testid="worktree-create-existing-branch"
            disabled={isSubmitting}
            selected={draft.existingBranch !== ""}
            aria-invalid={selectionError || undefined}
            aria-describedby={selectionError ? `${existingBranchId}-error` : undefined}
            className="h-auto min-h-input text-start"
          >
            {draft.existingBranch ? (
              <span className="min-w-0 font-mono wrap-anywhere">{draft.existingBranch}</span>
            ) : (
              m.workspace_none({}, { locale })
            )}
          </CommandSelectTrigger>
          <CommandSelectShell
            inputPlaceholder={m.workspace_search_branches({}, { locale })}
            inputProps={{ "aria-label": m.workspace_search_branches_9({}, { locale }) }}
          >
            <CommandList>
              <CommandEmpty>
                {m.workspace_no_branches_match_your_search({}, { locale })}
              </CommandEmpty>
              <BranchGroup
                heading={m.workspace_branches({}, { locale })}
                candidates={free}
                onSelect={branch => {
                  setDraft({ existingBranch: branch });
                  onBranchPickerOpenChange(false);
                }}
              />
              {/* Held branches stay visible and badged rather than hidden: the
                  user needs to see that the branch exists and who holds it. */}
              <BranchGroup
                heading={m.workspace_already_in_a_worktree({}, { locale })}
                candidates={held}
                onSelect={branch => {
                  setDraft({ existingBranch: branch });
                  onBranchPickerOpenChange(false);
                }}
              />
            </CommandList>
          </CommandSelectShell>
        </CommandSelect>
        {selectionError ? (
          <FieldError id={`${existingBranchId}-error`} data-testid="worktree-create-branch-error">
            {refusal?.message}
          </FieldError>
        ) : null}
      </Field>
    </div>
  );
}

function BranchGroup({
  heading,
  candidates,
  onSelect,
}: {
  heading: string;
  candidates: BranchCandidate[];
  onSelect: (branch: string) => void;
}) {
  if (candidates.length === 0) return null;

  return (
    <CommandSelectGroup heading={heading}>
      {candidates.map(candidate => (
        <CommandItem
          key={candidate.branch}
          value={candidate.branch}
          onSelect={() => onSelect(candidate.branch)}
          data-testid={`worktree-create-branch-option-${candidate.branch}`}
        >
          <span className="min-w-0 flex-1 font-mono text-mono-id wrap-anywhere">
            {candidate.branch}
          </span>
          {candidate.heldBy ? (
            <span className="max-w-1/2 text-form-hint wrap-anywhere text-muted-foreground">
              {candidate.heldBy}
            </span>
          ) : null}
        </CommandItem>
      ))}
    </CommandSelectGroup>
  );
}
