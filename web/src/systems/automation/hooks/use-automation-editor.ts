import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, useLayoutEffect, useState } from "react";
import { useSelector } from "@xstate/store-react";
import { useStoreBinding } from "@/hooks/use-store-binding";

import { AutomationApiError } from "../adapters/automation-api";
import {
  automationJobToFormDraft,
  automationTriggerToFormDraft,
  buildAutomationFormRequest,
  createAutomationFormDraft,
  type AutomationEditorSection,
  type AutomationFormDraft,
  type CreateAutomationFormDraftOptions,
} from "../lib/automation-form-draft";
import { automationFormOnComputer } from "../lib/automation-form-computer";
import { createAutomationDialogHandle } from "../lib/dialog-handle";
import type { WorkspaceOption } from "../lib/trigger-preview";
import { useAcceptAutomationSuggestion } from "./use-automation-suggestion-actions";
import type { AutomationJob, AutomationSuggestion, AutomationTrigger } from "../types";
import {
  useCreateAutomationJob,
  useCreateAutomationTrigger,
  useUpdateAutomationJob,
  useUpdateAutomationTrigger,
} from "./use-automation-actions";
import { createWorkspaceEditorLogic, type WorkspaceEditorFailure } from "./automation-editor-store";
import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  resolveEffectiveRunOnTarget,
  useComputers,
  useComputerWorkspaces,
} from "@/systems/computers";
import { useAgents } from "@/systems/agent";

/** What the save produced: the daemon entity decides the detail route. */
export type AutomationSaveResult =
  | { entity: "job"; automation: AutomationJob }
  | { entity: "trigger"; automation: AutomationTrigger };

interface AutomationEditorShared {
  draft: AutomationFormDraft;
  /** Opens with this section in view (the detail "Set up retries" opens Options). */
  section?: AutomationEditorSection;
}

export type AutomationEditorState =
  | (AutomationEditorShared & {
      mode: "create";
      suggestion?: Pick<AutomationSuggestion, "id" | "workspace_id">;
      /** Does = Start a Loop is fixed to the seeded Loop (Loop page "Automate"). */
      lockedLoop?: string;
    })
  | (AutomationEditorShared & {
      mode: "edit";
      entity: "job" | "trigger";
      id: string;
      profile: string;
    });

export interface AutomationEditorCreateOptions extends CreateAutomationFormDraftOptions {
  section?: AutomationEditorSection;
}

interface AutomationEditorParams {
  activeWorkspaceId?: string | null;
  onSaved?: (result: AutomationSaveResult) => void;
  workspaces?: ReadonlyArray<WorkspaceOption>;
}

const editorLogic = createWorkspaceEditorLogic<AutomationEditorState, AutomationSaveResult>();

function agentCatalogErrorMessage(error: unknown, locale = getLocale()): string | null {
  if (!(error instanceof Error))
    return error ? m.automation_unable_to_load_agents({}, { locale }) : null;
  return error.message.trim() || m.automation_unable_to_load_agents({}, { locale });
}

const NAME_TAKEN = /name already exists/i;

/** A name conflict belongs to the Name field; anything else stays a dialog alert. */
export function automationSaveFailure(name: string, locale = getLocale()) {
  return (error: unknown): WorkspaceEditorFailure => {
    if (
      error instanceof AutomationApiError &&
      error.status === 409 &&
      NAME_TAKEN.test(error.message)
    ) {
      const message = m.automation_an_automation_named_value_already_exists(
        { value: name.trim() },
        { locale }
      );
      return { submitError: message, submitErrorField: "name", toastError: message };
    }
    if (error instanceof AutomationApiError && error.status === 0) {
      return {
        submitError: m.automation_couldnt_save_the_automation_check_your_connection_and(
          {},
          { locale }
        ),
        toastError: m.automation_couldnt_save_the_automation({}, { locale }),
      };
    }
    if (error instanceof AutomationApiError && error.code === "action_not_found") {
      const message = m.automation_save_action_gone({}, { locale });
      return { submitError: message, toastError: message };
    }
    const detail =
      error instanceof Error && error.message.trim() !== ""
        ? error.message.trim()
        : m.automation_couldnt_save_the_automation({}, { locale });
    return { submitError: detail, toastError: detail };
  };
}

function projectActiveWorkspaceOptions(
  workspaces: ReadonlyArray<{ id: string; name: string; archived_at?: string | null }>
): WorkspaceOption[] {
  const active: WorkspaceOption[] = [];
  for (const workspace of workspaces) {
    if (!workspace.archived_at) {
      active.push({ id: workspace.id, name: workspace.name });
    }
  }
  return active;
}

function useAutomationEditorTarget(
  editor: AutomationEditorState | null,
  activeWorkspaceId: AutomationEditorParams["activeWorkspaceId"],
  workspaces: AutomationEditorParams["workspaces"]
) {
  const suggestion = editor?.mode === "create" ? editor.suggestion : undefined;
  const creatingJob = editor?.mode === "create" && !suggestion && editor.draft.start === "schedule";
  const computers = useComputers({ enabled: creatingJob });
  const requestedComputerId = normalizeComputerId(editor?.draft.computerId);
  const targetComputerId =
    creatingJob && computers.data
      ? resolveEffectiveRunOnTarget({
          requested: requestedComputerId,
          local: computers.localView,
          computers: computers.computerViews,
          loadBalancingEnabled: false,
          allowAuto: false,
        })
      : requestedComputerId;
  const isRemoteComputer = isRemoteComputerId(targetComputerId);
  const remoteWorkspacesQuery = useComputerWorkspaces(
    targetComputerId,
    editor !== null && isRemoteComputer
  );
  const effectiveWorkspaces: ReadonlyArray<WorkspaceOption> | undefined = isRemoteComputer
    ? projectActiveWorkspaceOptions(remoteWorkspacesQuery.data ?? [])
    : workspaces;
  // A global automation still addresses the active project's agents on the chosen computer.
  const agentsQuery = useAgents(
    isRemoteComputer
      ? (editor?.draft.workspace_id ?? null)
      : (suggestion?.workspace_id ?? activeWorkspaceId),
    { computerId: targetComputerId }
  );
  return { suggestion, creatingJob, targetComputerId, effectiveWorkspaces, agentsQuery };
}

function useAutomationEditorSave(
  targetComputerId: ComputerId,
  locale: ReturnType<typeof useLocale>
) {
  const acceptSuggestion = useAcceptAutomationSuggestion();
  const createJob = useCreateAutomationJob();
  const updateJob = useUpdateAutomationJob();
  const createTrigger = useCreateAutomationTrigger();
  const updateTrigger = useUpdateAutomationTrigger();

  return async (current: AutomationEditorState): Promise<AutomationSaveResult> => {
    const request = buildAutomationFormRequest(current.draft);
    if (current.mode === "create" && current.suggestion) {
      const { id: suggestionID, workspace_id: workspaceID } = current.suggestion;
      if (
        request.entity !== "job" ||
        request.create.scope !== "workspace" ||
        request.create.workspace_id !== workspaceID
      ) {
        throw new Error(m.automation_routine_schedule({}, { locale }));
      }
      const { job } = await acceptSuggestion.mutateAsync({
        workspaceID,
        suggestionID,
        job: request.create,
      });
      return { entity: "job", automation: job };
    }
    if (request.entity === "job") {
      const automation =
        current.mode === "create"
          ? await createJob.mutateAsync({ ...request.create, computerId: targetComputerId })
          : await updateJob.mutateAsync({
              computerId: targetComputerId,
              data: request.update,
              id: current.id,
              profile: current.profile,
            });
      return { entity: "job", automation };
    }
    const automation =
      current.mode === "create"
        ? await createTrigger.mutateAsync(request.create)
        : await updateTrigger.mutateAsync({
            data: request.update,
            id: current.id,
            profile: current.profile,
          });
    return { entity: "trigger", automation };
  };
}

/**
 * One create/edit controller for every automation. Shared by the listing
 * (create + deep links) and the detail page (edit, optionally at a section).
 * The Starts choice decides whether the save creates a job or a trigger.
 */
export function useAutomationEditor({
  activeWorkspaceId,
  onSaved,
  workspaces,
}: AutomationEditorParams) {
  const locale = useLocale();

  const { store } = useStoreBinding(activeWorkspaceId, () =>
    editorLogic.createStore({ workspaceId: activeWorkspaceId })
  );
  const editor = useSelector(store, snapshot => snapshot.context.editor);
  const pendingRequest = useSelector(store, snapshot => snapshot.context.pendingRequest);
  const submitError = useSelector(store, snapshot => snapshot.context.submitError);
  const submitErrorField = useSelector(store, snapshot => snapshot.context.submitErrorField);
  const [handle] = useState(createAutomationDialogHandle);
  const { suggestion, creatingJob, targetComputerId, effectiveWorkspaces, agentsQuery } =
    useAutomationEditorTarget(editor, activeWorkspaceId, workspaces);
  const save = useAutomationEditorSave(targetComputerId, locale);
  const handleSaveSucceeded = useEffectEvent((result: AutomationSaveResult) => onSaved?.(result));

  useLayoutEffect(
    () => () => {
      store.trigger.lifecycleDisposed();
    },
    [store]
  );

  useEffect(() => {
    const succeeded = store.on("saveSucceeded", event => handleSaveSucceeded(event.result));
    return () => {
      succeeded.unsubscribe();
    };
  }, [store]);

  const open = (next: AutomationEditorState) =>
    store.trigger.editorOpened({ editor: next, workspaceId: activeWorkspaceId });

  const openCreate = ({ section, ...draftOptions }: AutomationEditorCreateOptions = {}) =>
    open({
      draft: createAutomationFormDraft(activeWorkspaceId, draftOptions, locale),
      lockedLoop: draftOptions.loop,
      mode: "create",
      section,
    });

  const openSuggestion = (proposal: AutomationSuggestion) =>
    open({
      mode: "create",
      draft: automationJobToFormDraft(proposal.payload),
      suggestion: { id: proposal.id, workspace_id: proposal.workspace_id },
    });

  const openEdit = (
    automation: AutomationJob | AutomationTrigger,
    { section, computerId }: { section?: AutomationEditorSection; computerId?: ComputerId } = {}
  ) => {
    const isTrigger = "event" in automation;
    open({
      draft: isTrigger
        ? automationTriggerToFormDraft(automation)
        : automationJobToFormDraft(automation, computerId),
      entity: isTrigger ? "trigger" : "job",
      id: automation.id,
      mode: "edit",
      profile: automation.profile_name,
      section,
    });
  };

  /** The save and the form use the computer that runs the job, also when it is not the chosen one. */
  const effectiveDraft = (draft: AutomationFormDraft) =>
    creatingJob ? automationFormOnComputer(draft, targetComputerId) : draft;

  const close = () => store.trigger.editorClosed();

  const handleSubmit = () => {
    if (!editor) return;
    const current = { ...editor, draft: effectiveDraft(editor.draft) };
    store.trigger.submissionRequested({
      describeFailure: automationSaveFailure(current.draft.name, locale),
      execute: () => save(current),
      successMessage: (mode, result) =>
        mode === "create"
          ? m.automation_created_name({ name: result.automation.name }, { locale })
          : m.automation_saved_name({ name: result.automation.name }, { locale }),
      workspaceId: activeWorkspaceId,
    });
  };

  const editorDialogProps = {
    activeWorkspaceId: suggestion?.workspace_id ?? activeWorkspaceId,
    agents: agentsQuery.data ?? [],
    agentsError: agentCatalogErrorMessage(agentsQuery.error, locale),
    agentsLoading: agentsQuery.isLoading,
    handle,
    workspaces: effectiveWorkspaces,
    editor: editor
      ? {
          ...editor,
          suggestionID: suggestion?.id,
          draft: effectiveDraft(editor.draft),
          isPending: pendingRequest !== null,
          onCancel: close,
          onChange: (draft: AutomationFormDraft) =>
            store.trigger.draftChanged({ draft: { ...editor, draft } }),
          onSubmit: handleSubmit,
          submitError,
          submitErrorField,
        }
      : null,
  };

  return { close, editor, editorDialogProps, openCreate, openEdit, openSuggestion };
}
