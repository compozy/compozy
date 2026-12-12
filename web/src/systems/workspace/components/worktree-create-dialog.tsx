import { ArrowRight, FolderGit2 } from "@compozy/ui/icons";
import { useState, type ComponentProps } from "react";

import {
  Button,
  Disclosure,
  Dialog,
  DialogContent,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogFooter,
  EntityDialogHeader,
  Field,
  FieldError,
  FieldDescription,
  FieldLabel,
  Icon,
  Input,
  MonoId,
  StateGlyph,
  Surface,
} from "@compozy/ui";

import type { WorktreeCreateDialogModel } from "../hooks/use-worktree-create-dialog";
import { WorktreeCreateAdvancedFields } from "./worktree-create-advanced-fields";
import { WorktreePath } from "./worktree-path";
import { ProfileDestinationChip } from "@/systems/profiles";

export interface WorktreeCreateDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceName: string;
  model: WorktreeCreateDialogModel;
  finalFocus?: ComponentProps<typeof DialogContent>["finalFocus"];
  /** Jump to the worktree already holding a refused branch (US-002 EC-2). */
  onSelectHoldingWorktree?: (worktreeId: string) => void;
}

export function WorktreeCreateDialog({
  open,
  onOpenChange,
  workspaceName,
  model,
  finalFocus,
  onSelectHoldingWorktree,
}: WorktreeCreateDialogProps) {
  const [branchPickerOpen, setBranchPickerOpen] = useState(false);
  const { draft, setDraft, fieldError, refusal, isSubmitting, heldByWorktree } = model;

  const showSummary = !fieldError || (fieldError !== "name" && !model.advancedOpen);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        finalFocus={finalFocus}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("sm")}`}
        data-testid="worktree-create-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          icon={FolderGit2}
          eyebrow={`Project · ${workspaceName}`}
          title="New worktree"
          description={`A separate checkout of ${workspaceName} on its own branch and directory.`}
          // Closing never aborts the create: the daemon materializes in the
          // background and the row is already pending in every list.
          onClose={() => onOpenChange(false)}
        />

        <form
          className="contents"
          onSubmit={event => {
            event.preventDefault();
            model.submit();
          }}
        >
          <EntityDialogBody data-testid="worktree-create-dialog-body">
            <Field>
              <FieldLabel htmlFor="worktree-name">Name</FieldLabel>
              <Input
                id="worktree-name"
                data-testid="worktree-create-name"
                value={draft.name}
                disabled={isSubmitting}
                // The generated suggestion lives in the placeholder only —
                // prefilling it would claim the user chose this name.
                placeholder={model.generatedName}
                aria-invalid={fieldError === "name" || undefined}
                aria-describedby={
                  fieldError === "name" ? "worktree-name-error" : "worktree-name-hint"
                }
                onChange={event => setDraft({ name: event.target.value })}
              />
              {fieldError === "name" ? (
                <FieldError data-testid="worktree-create-name-error" id="worktree-name-error">
                  {refusal?.message}
                </FieldError>
              ) : (
                <FieldDescription id="worktree-name-hint">
                  Leave blank to use the suggested name.
                </FieldDescription>
              )}
            </Field>

            <Disclosure
              className="mt-3"
              label="Advanced"
              open={model.advancedOpen}
              onOpenChange={model.setAdvancedOpen}
              triggerProps={{
                "data-testid": "worktree-create-advanced-toggle",
                disabled: isSubmitting,
                className: "min-h-8 max-[760px]:min-h-button-cta-lg",
              }}
              contentProps={{ className: "pt-3" }}
            >
              <WorktreeCreateAdvancedFields
                model={model}
                branchPickerOpen={branchPickerOpen}
                onBranchPickerOpenChange={setBranchPickerOpen}
              />
            </Disclosure>
            {refusal && showSummary ? (
              <FieldError className="mt-2">{refusal.message}</FieldError>
            ) : null}

            {isSubmitting ? (
              <p className="mt-3 text-form-hint text-muted-foreground">
                Closing this dialog leaves creation running in the background.
              </p>
            ) : null}
            {model.pendingWorktree ? (
              <Surface
                variant="sunken"
                size="compact"
                data-testid="worktree-create-pending"
                className="mt-4 flex flex-wrap items-center gap-3"
              >
                <StateGlyph state="running" />
                <span role="status" className="flex min-w-0 grow basis-36 flex-col gap-0.5">
                  <span className="text-small-body font-medium wrap-anywhere text-fg">
                    {model.pendingWorktree.name}
                  </span>
                  <span className="text-form-hint wrap-anywhere text-muted-foreground">
                    {model.pendingWorktree.pending_phase
                      ? `${model.pendingWorktree.pending_phase}…`
                      : "materializing…"}
                  </span>
                </span>
                {/* Cancels the accepted creation daemon-side and unwinds its
                    artifacts — closing the dialog would leave it running. */}
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-busy={model.isCancelling}
                  disabled={model.isCancelling}
                  data-testid="worktree-create-cancel-creation"
                  onClick={model.cancelCreate}
                >
                  {model.isCancelling ? "Cancelling…" : "Cancel creation"}
                </Button>
              </Surface>
            ) : null}

            {model.cancelError ? (
              <FieldError className="mt-2" data-testid="worktree-create-cancel-error">
                {model.cancelError}
              </FieldError>
            ) : null}

            {model.materializationError ? (
              <FieldError className="mt-2" data-testid="worktree-create-error">
                {model.materializationError}
              </FieldError>
            ) : null}

            {heldByWorktree && onSelectHoldingWorktree ? (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                className="mt-4"
                data-testid="worktree-create-select-holder"
                onClick={() => {
                  onSelectHoldingWorktree(heldByWorktree.id);
                  onOpenChange(false);
                }}
              >
                <Icon as={ArrowRight} size="sm" />
                Select that worktree instead
              </Button>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            cancelLabel={isSubmitting ? "Close" : "Cancel"}
            cancelDisabled={false}
            cancelTestId="worktree-create-cancel"
            hint={<WorktreeCreateFooterHint model={model} />}
            hintTestId="worktree-create-preview"
            isSaving={isSubmitting}
            onCancel={() => onOpenChange(false)}
            primaryDisabled={!model.canSubmit}
            primaryLabel={isSubmitting ? "Creating…" : "Create worktree"}
            primaryTestId="worktree-create-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}

/**
 * `branch → path`, and under the aggregate the profile the worktree will belong
 * to. The path is omitted when the placement root is unknown, because the root
 * is operator-configurable and guessing it would preview a directory the daemon
 * will not create.
 */
function WorktreeCreateFooterHint({ model }: { model: WorktreeCreateDialogModel }) {
  const destination = model.profileDestination ? (
    <ProfileDestinationChip profile={model.profileDestination} />
  ) : null;
  // A refused existing-branch pick leaves no valid derivation to show, but the
  // destination is a standing guardrail rather than part of the preview.
  if (!model.preview || model.fieldError === "branch") return destination;

  return (
    <span className="flex w-full min-w-0 flex-col items-start gap-1">
      <span className="flex w-full min-w-0 items-center gap-1.5">
        <MonoId
          className={model.preview.path ? "max-w-1/2" : "max-w-full"}
          title={model.preview.branch}
          value={model.preview.branch}
          preserveCase
        />
        {model.preview.path ? (
          <>
            <Icon as={ArrowRight} size="xs" className="shrink-0 text-faint" />
            <WorktreePath className="min-w-0 flex-1" path={model.preview.path} />
          </>
        ) : null}
      </span>
      {destination}
    </span>
  );
}
