import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Zap } from "@compozy/ui/icons";

import { Dialog, DialogContent, EntityDialogHeader, dialogShellClass } from "@compozy/ui";

import type { AutomationDialogHandle } from "../lib/dialog-handle";
import type { AutomationEditorSection, AutomationFormDraft } from "../lib/automation-form-draft";
import type { WorkspaceOption } from "../lib/trigger-preview";
import { AutomationForm } from "./automation-form/automation-form";
import type { AgentPayload } from "@/systems/agent";
import { useAggregateDestination } from "@/systems/profiles";

export interface AutomationEditorDialogState {
  /** The saved automation that the editor changes. */
  id?: string;
  draft: AutomationFormDraft;
  suggestionID?: string;
  isPending: boolean;
  lockedLoop?: string;
  mode: "create" | "edit";
  profile?: string;
  onCancel: () => void;
  onChange: (draft: AutomationFormDraft) => void;
  onSubmit: () => void;
  section?: AutomationEditorSection;
  submitError?: string | null;
  submitErrorField?: "name" | null;
}

interface AutomationEditorDialogProps {
  activeWorkspaceId?: string | null;
  /** Agent catalog for the target selector. */
  agents?: AgentPayload[];
  /** Initial loading state for the agent target catalog. */
  agentsLoading?: boolean;
  /** Agent target catalog failure, preserved by the selector. */
  agentsError?: string | null;
  editor: AutomationEditorDialogState | null;
  handle?: AutomationDialogHandle;
  workspaces?: ReadonlyArray<WorkspaceOption>;
}

const WIDE_CONTENT_CLASS = `text-fg grid-rows-[auto_minmax(0,1fr)] ${dialogShellClass("lg", {
  fill: true,
})}`;

/** One create/edit dialog for every automation; Starts decides job vs trigger. */
export function AutomationEditorDialog({
  activeWorkspaceId,
  agents,
  agentsLoading,
  agentsError,
  editor,
  handle,
  workspaces,
}: AutomationEditorDialogProps) {
  const locale = useLocale();

  const aggregateDestination = useAggregateDestination();
  const isEdit = editor?.mode === "edit";

  return (
    <Dialog
      disablePointerDismissal
      handle={handle}
      open={editor !== null}
      onOpenChange={open => {
        if (!open) editor?.onCancel();
      }}
    >
      {editor ? (
        <DialogContent
          unframed
          className={WIDE_CONTENT_CLASS}
          data-testid="automation-editor-dialog"
        >
          <EntityDialogHeader
            description={
              isEdit ? (
                m.automation_changes_apply_from_the_next_run({}, { locale })
              ) : (
                <>
                  {m.automation_choose({}, { locale })}{" "}
                  <b className="font-medium text-fg">
                    {m.automation_when_it_starts_2({}, { locale })}
                  </b>{" "}
                  {m.automation_and_3({}, { locale })}{" "}
                  <b className="font-medium text-fg">
                    {m.automation_what_it_does_2({}, { locale })}
                  </b>
                  {m.automation_you_can_turn_it_off_any_time({}, { locale })}
                </>
              )
            }
            eyebrow={m.automation_automation({}, { locale })}
            icon={Zap}
            title={
              isEdit
                ? m.automation_edit_automation({}, { locale })
                : m.automation_new_automation({}, { locale })
            }
          />
          <AutomationForm
            activeWorkspaceId={activeWorkspaceId}
            agents={agents}
            agentsError={agentsError}
            agentsLoading={agentsLoading}
            automationId={editor.id}
            draft={editor.draft}
            suggestionID={editor.suggestionID}
            isPending={editor.isPending}
            lockedLoop={editor.lockedLoop}
            mode={editor.mode}
            onCancel={editor.onCancel}
            onChange={editor.onChange}
            onSubmit={editor.onSubmit}
            profile={editor.mode === "edit" ? editor.profile : aggregateDestination || undefined}
            profileDestination={isEdit ? null : aggregateDestination}
            section={editor.section}
            submitError={editor.submitError}
            submitErrorField={editor.submitErrorField}
            workspaces={workspaces}
          />
        </DialogContent>
      ) : null}
    </Dialog>
  );
}
