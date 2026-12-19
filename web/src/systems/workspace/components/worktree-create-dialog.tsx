import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, FolderGit2 } from "@compozy/ui/icons";
import { useId, useState, type ComponentProps } from "react";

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
  const locale = useLocale();

  const [branchPickerOpen, setBranchPickerOpen] = useState(false);
  const { fieldError, refusal, isSubmitting, heldByWorktree } = model;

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
          eyebrow={m.workspace_project_workspace_name(
            { workspace_name: workspaceName },
            { locale }
          )}
          title={m.workspace_new_worktree({}, { locale })}
          description={m.workspace_a_separate_checkout_of_workspace_name_on_its(
            { workspace_name: workspaceName },
            { locale }
          )}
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
            <WorktreeNameField model={model} />

            <Disclosure
              className="mt-3"
              label={m.workspace_advanced({}, { locale })}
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

            <WorktreeCreationStatus model={model} />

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
                {m.workspace_select_that_worktree_instead({}, { locale })}
              </Button>
            ) : null}
          </EntityDialogBody>

          <EntityDialogFooter
            cancelLabel={
              isSubmitting ? m.workspace_close({}, { locale }) : m.workspace_cancel({}, { locale })
            }
            cancelDisabled={false}
            cancelTestId="worktree-create-cancel"
            hint={<WorktreeCreateFooterHint model={model} />}
            hintTestId="worktree-create-preview"
            isSaving={isSubmitting}
            onCancel={() => onOpenChange(false)}
            primaryDisabled={!model.canSubmit}
            primaryLabel={
              isSubmitting
                ? m.workspace_creating({}, { locale })
                : m.workspace_create_worktree({}, { locale })
            }
            primaryTestId="worktree-create-submit"
            primaryType="submit"
          />
        </form>
      </DialogContent>
    </Dialog>
  );
}

function WorktreeNameField({ model }: { model: WorktreeCreateDialogModel }) {
  const locale = useLocale();

  const nameId = useId();
  const descriptionId = useId();
  const { draft, setDraft, fieldError, refusal, isSubmitting } = model;

  return (
    <Field>
      <FieldLabel htmlFor={nameId}>{m.workspace_name({}, { locale })}</FieldLabel>
      <Input
        id={nameId}
        data-testid="worktree-create-name"
        value={draft.name}
        disabled={isSubmitting}
        // The generated suggestion lives in the placeholder only —
        // prefilling it would claim the user chose this name.
        placeholder={model.generatedName}
        aria-invalid={fieldError === "name" || undefined}
        aria-describedby={descriptionId}
        onChange={event => setDraft({ name: event.target.value })}
      />
      {fieldError === "name" ? (
        <FieldError data-testid="worktree-create-name-error" id={descriptionId}>
          {refusal?.message}
        </FieldError>
      ) : (
        <FieldDescription id={descriptionId}>
          {m.workspace_leave_blank_to_use_the_suggested_name({}, { locale })}
        </FieldDescription>
      )}
    </Field>
  );
}

function WorktreeCreationStatus({ model }: { model: WorktreeCreateDialogModel }) {
  const locale = useLocale();

  const {
    isSubmitting,
    pendingWorktree,
    isCancelling,
    cancelCreate,
    cancelError,
    materializationError,
  } = model;

  return (
    <>
      {isSubmitting ? (
        <p className="mt-3 text-form-hint text-muted-foreground">
          {m.workspace_closing_this_dialog_leaves_creation_running_in_the({}, { locale })}
        </p>
      ) : null}
      {pendingWorktree ? (
        <Surface
          variant="sunken"
          size="compact"
          data-testid="worktree-create-pending"
          className="mt-4 flex flex-wrap items-center gap-3"
        >
          <StateGlyph state="running" />
          <span role="status" className="flex min-w-0 grow basis-36 flex-col gap-0.5">
            <span className="text-small-body font-medium wrap-anywhere text-fg">
              {pendingWorktree.name}
            </span>
            <span className="text-form-hint wrap-anywhere text-muted-foreground">
              {pendingWorktree.pending_phase
                ? `${pendingWorktree.pending_phase}…`
                : m.workspace_materializing({}, { locale })}
            </span>
          </span>
          {/* Only this action cancels creation and unwinds daemon artifacts. */}
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-busy={isCancelling}
            disabled={isCancelling}
            data-testid="worktree-create-cancel-creation"
            onClick={cancelCreate}
          >
            {isCancelling
              ? m.workspace_cancelling({}, { locale })
              : m.workspace_cancel_creation({}, { locale })}
          </Button>
        </Surface>
      ) : null}

      {cancelError ? (
        <FieldError className="mt-2" data-testid="worktree-create-cancel-error">
          {cancelError}
        </FieldError>
      ) : null}

      {materializationError ? (
        <FieldError className="mt-2" data-testid="worktree-create-error">
          {materializationError}
        </FieldError>
      ) : null}
    </>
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
