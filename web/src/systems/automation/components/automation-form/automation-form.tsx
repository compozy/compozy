import { useState, type RefObject } from "react";

import { EntityDialogBody } from "@compozy/ui";

import { useAutomationComputerStep } from "../../hooks/use-automation-computer-step";
import { useAutomationTemplates } from "../../hooks/use-automation-checks";
import { useAutomationForm, type AutomationFormModel } from "../../hooks/use-automation-form";
import { useAutomationOptionsFold } from "../../hooks/use-automation-options-fold";
import { useGithubTriggerMissing } from "../../hooks/use-github-trigger-source";
import {
  automationFormEntity,
  type AutomationEditorSection,
  type AutomationFormDraft,
} from "../../lib/automation-form-draft";
import type { FilterRuleRow } from "../../lib/automation-filter-rules";
import { isCheckObject } from "../../lib/automation-precheck";
import type { WorkspaceOption } from "../../lib/trigger-preview";
import { AutomationEditorSentenceBar } from "./automation-editor-sentence-bar";
import {
  AutomationFormErrorAlert,
  AutomationFormFooter,
  AutomationNameSection,
} from "./automation-form-parts";
import { AutomationOptions } from "./automation-options";
import { CheckFirstSection } from "./check-first/check-first-section";
import { DoesSection } from "./does/does-section";
import { OnlyIfSection } from "./only-if/only-if-section";
import { AutomationPreview } from "./preview/automation-preview";
import { StartsSection } from "./starts/starts-section";
import { WhereSection } from "./where-section";
import type { AgentPayload } from "@/systems/agent";

export interface AutomationFormProps {
  /** The saved automation that the form edits. */
  automationId?: string;
  activeWorkspaceId?: string | null;
  agents?: AgentPayload[];
  agentsError?: string | null;
  agentsLoading?: boolean;
  draft: AutomationFormDraft;
  suggestionID?: string;
  isPending: boolean;
  lockedLoop?: string;
  mode: "create" | "edit";
  onCancel: () => void;
  onChange: (draft: AutomationFormDraft) => void;
  onSubmit: () => void;
  /** The profile a creation lands in while the aggregate is on (ADR-005). */
  profileDestination?: string | null;
  profile?: string;
  section?: AutomationEditorSection;
  submitError?: string | null;
  submitErrorField?: "name" | null;
  workspaces?: ReadonlyArray<WorkspaceOption>;
}

const EMPTY_AGENTS: AgentPayload[] = [];
const EMPTY_RULES: readonly FilterRuleRow[] = [];

/** The name error sits on the Name field; any other save error is a dialog alert. */
function splitSubmitError(
  submitError: string | null | undefined,
  field: "name" | null | undefined
): { nameError: string | null; dialogError: string | null } {
  const error = submitError ?? null;
  return field === "name"
    ? { nameError: error, dialogError: null }
    : { nameError: null, dialogError: error };
}

/** Name → Where → Starts → Check first or Only if → Does → Options, with the live sentence and the preview swap. */
export function AutomationForm(props: AutomationFormProps) {
  const { draft, isPending, mode, section } = props;
  const form = useAutomationForm({
    profile: props.profile,
    activeWorkspaceId: props.activeWorkspaceId,
    draft,
    isPending,
    lockedLoop: props.lockedLoop,
    mode,
    onChange: props.onChange,
    onSubmit: props.onSubmit,
    workspaces: props.workspaces,
  });
  // View state, not draft state: the dialog unmounts the content on close.
  const [previewing, setPreviewing] = useState(false);
  const {
    open: optionsOpen,
    ref: optionsRef,
    setOpen: setOptionsOpen,
  } = useAutomationOptionsFold(form.optionsDefaultOpen, section);
  const { nameError, dialogError } = splitSubmitError(props.submitError, props.submitErrorField);

  return (
    <form
      className="flex min-h-0 flex-col"
      data-entity={automationFormEntity(draft)}
      data-testid="automation-form"
      onSubmit={form.handleSubmit}
    >
      <AutomationEditorSentenceBar
        onlyReports={Boolean(form.thenRun?.block)}
        ready={form.ready}
        sentence={form.sentence}
      />
      <EntityDialogBody className="@container/automation" data-testid="automation-form-body">
        {previewing ? (
          <AutomationPreview
            draft={draft}
            mode={mode}
            now={form.now}
            suggestionID={props.suggestionID}
            sentence={form.sentence}
            timeZone={form.effectiveTimeZone}
          />
        ) : (
          <AutomationFormFields
            form={form}
            formProps={props}
            nameError={nameError}
            onOptionsOpenChange={setOptionsOpen}
            optionsOpen={optionsOpen}
            optionsRef={optionsRef}
          />
        )}
      </EntityDialogBody>
      <AutomationFormErrorAlert error={dialogError} />
      <AutomationFormFooter
        destination={form.destination}
        isPending={isPending}
        mode={mode}
        onCancel={props.onCancel}
        onTogglePreview={() => setPreviewing(current => !current)}
        previewing={previewing}
        profileDestination={props.profileDestination}
        ready={form.ready}
      />
    </form>
  );
}

/** The step between Starts and Does: conditions for an event, or a check for a schedule. */
function middleStep(
  draft: AutomationFormDraft,
  checksSupported: boolean
): "only-if" | "check-first" | null {
  if (draft.start !== "schedule") return "only-if";
  return checksSupported || draft.precheck ? "check-first" : null;
}

/** The rules of the source and its example. The rules of a ready trigger do not go to a link. */
function onlyIfSource(
  draft: AutomationFormDraft,
  templates: ReturnType<typeof useAutomationTemplates>["templates"]
) {
  const templateId = draft.start === "event" ? draft.template_id : undefined;
  const sample = templates.find(template => template.id === templateId)?.sample;
  const kept = draft.template_id && !templateId ? undefined : draft.rules;
  return {
    template: Boolean(templateId),
    rules: kept ?? EMPTY_RULES,
    sample: isCheckObject(sample) ? sample : undefined,
  };
}

function AutomationFormFields({
  form,
  formProps,
  nameError,
  onOptionsOpenChange,
  optionsOpen,
  optionsRef,
}: {
  form: AutomationFormModel;
  formProps: AutomationFormProps;
  nameError: string | null;
  onOptionsOpenChange: (open: boolean) => void;
  optionsOpen: boolean;
  optionsRef: RefObject<HTMLDivElement | null>;
}) {
  const { draft, mode } = formProps;
  const hasComputerStep = useAutomationComputerStep();
  const checks = useAutomationTemplates({
    workspaceId: form.effectiveScope === "workspace" ? (draft.workspace_id ?? "") : "",
    profile: form.profile,
    computerId: draft.computerId,
  });
  const githubMissing = useGithubTriggerMissing(draft.start === "event", draft.computerId);
  const { suggestionID } = formProps;
  const showWhere = !suggestionID && hasComputerStep && draft.start === "schedule";
  const startsNumber = showWhere ? 3 : 2;
  const step = middleStep(draft, checks.supported);
  return (
    <>
      <AutomationNameSection error={nameError} name={draft.name} onName={form.onName} />
      {showWhere ? (
        <WhereSection
          computerId={draft.computerId}
          mode={mode}
          number={2}
          onComputerChange={form.onComputerChange}
          timeZone={form.timeZone}
        />
      ) : null}
      <StartsSection
        routine={Boolean(suggestionID)}
        draft={draft}
        form={form}
        mode={mode}
        number={startsNumber}
        githubMissing={githubMissing}
        readyTriggers={checks.supported}
      />
      {step === "only-if" ? (
        <OnlyIfSection
          {...onlyIfSource(draft, checks.templates)}
          conditions={draft.conditions}
          form={form}
          number={startsNumber + 1}
        />
      ) : null}
      {step === "check-first" ? (
        <CheckFirstSection
          automationId={formProps.automationId}
          draft={draft}
          form={form}
          number={startsNumber + 1}
        />
      ) : null}
      <DoesSection
        agents={formProps.agents ?? EMPTY_AGENTS}
        agentsError={formProps.agentsError ?? null}
        agentsLoading={formProps.agentsLoading ?? false}
        draft={draft}
        form={form}
        lockedLoop={formProps.lockedLoop}
        mode={suggestionID ? "edit" : mode}
        number={startsNumber + (step ? 2 : 1)}
      />
      <AutomationOptions
        draft={draft}
        form={form}
        onOpenChange={onOptionsOpenChange}
        open={optionsOpen}
        ref={optionsRef}
      />
    </>
  );
}
