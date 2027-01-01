import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Field, FieldDescription, FieldLabel, Input, PillGroup } from "@compozy/ui";

import { useAutomationCheckTest } from "../../../hooks/use-automation-checks";
import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import {
  automationCheckChoice,
  CHECK_KINDS,
  checkChoiceLabel,
  checkNeedsProject,
  checkParams,
  createCheck,
  sameCheck,
  type AutomationCheckChoice,
} from "../../../lib/automation-precheck";
import type { AutomationPrecheck } from "../../../types";
import { AutomationFormSection } from "../automation-form-section";
import { CheckScriptFields } from "./check-script-fields";
import { CheckAddressFields, CheckFileFields, CheckToolFields } from "./check-source-fields";
import { CheckSwitchLine } from "./check-switch-line";
import { CheckTestLine } from "./check-test-line";
import type { ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";

interface CheckFirstSectionProps {
  /** The saved job. A new automation has no check to test yet. */
  automationId?: string;
  draft: AutomationFormDraft;
  form: AutomationFormModel;
  number: number;
}

/** Parameters that the editor does not show. They stay when the person saves. */
function hasOtherSettings(check: AutomationPrecheck): boolean {
  const params = checkParams(check);
  return Boolean(check.filter?.length) || "pointer" in params || "params" in params;
}

/** Check first (schedules): what to read before each run, and a test that changes nothing. */
export function CheckFirstSection({ automationId, draft, form, number }: CheckFirstSectionProps) {
  const locale = useLocale();
  const check = draft.precheck ?? null;
  const choice = automationCheckChoice(check);
  const hasProject = form.effectiveScope === "workspace";
  // The fields of each kind stay, so a person can compare two kinds without a loss.
  const [kept, setKept] = useState<Partial<Record<AutomationCheckChoice, AutomationPrecheck>>>({});
  // Nobody can add the check of an extension here. A job that has one keeps it.
  const choices: readonly AutomationCheckChoice[] =
    choice === "extension" || kept.extension
      ? ["none", ...CHECK_KINDS, "extension"]
      : ["none", ...CHECK_KINDS];

  const handleChoice = (next: AutomationCheckChoice) => {
    if (next === choice) return;
    if (check) setKept(current => ({ ...current, [choice]: check }));
    if (next === "none") {
      form.onCheckChange(null);
      return;
    }
    const restored = kept[next];
    if (restored) form.onCheckChange(restored);
    else if (next !== "extension") form.onCheckChange(createCheck(next));
  };

  return (
    <AutomationFormSection
      data-testid="automation-form-check-first"
      description={m.automation_check_first_hint({}, { locale })}
      number={number}
      title={m.automation_check_first({}, { locale })}
    >
      <PillGroup
        aria-label={m.automation_check_first({}, { locale })}
        className="max-w-full flex-wrap"
        items={choices.map(value => ({
          value,
          label: checkChoiceLabel(value, locale),
          disabled: value !== choice && checkNeedsProject(value) && !hasProject,
          testId: `automation-check-${value}`,
        }))}
        onChange={handleChoice}
        size="sm"
        value={choice}
      />
      {hasProject ? null : (
        <FieldDescription>{m.automation_check_needs_project({}, { locale })}</FieldDescription>
      )}
      {check ? (
        <CheckFields
          automationId={automationId}
          check={check}
          choice={choice}
          draft={draft}
          form={form}
          key={choice}
        />
      ) : (
        <p className="text-small-body text-muted-foreground">
          {m.automation_check_none_hint({}, { locale })}
        </p>
      )}
    </AutomationFormSection>
  );
}

function CheckFields({
  automationId,
  check,
  choice,
  draft,
  form,
}: {
  automationId?: string;
  check: AutomationPrecheck;
  choice: AutomationCheckChoice;
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}) {
  const locale = useLocale();
  const { destination } = useProfileReadScope();
  const profile = form.profile ?? destination;
  const owner = checkOwner(draft, form, profile);
  const test = useAutomationCheckTest({
    id: automationId ?? "",
    profile,
    check: form.savedCheck,
    computerId: draft.computerId,
  });
  const untestable = !automationId
    ? m.automation_check_test_after_create({}, { locale })
    : sameCheck(check, form.savedCheck)
      ? undefined
      : m.automation_check_test_after_save({}, { locale });
  const change = form.onCheckChange;
  return (
    <>
      <div className="overflow-hidden rounded-lg bg-sunken">
        <div className="flex flex-col gap-4 p-3.5">
          <CheckKindFields
            check={check}
            choice={choice}
            computerId={draft.computerId}
            onChange={change}
            owner={owner}
          />
          <CheckSwitchLine
            checked={check.run_on_first ?? false}
            hint={m.automation_check_first_run_hint({}, { locale })}
            id="automation-check-first-run"
            label={m.automation_check_first_run({}, { locale })}
            onChange={runOnFirst => change({ ...check, run_on_first: runOnFirst })}
          />
        </div>
        <CheckTestLine disabledReason={untestable} test={test} />
      </div>
      <FieldDescription>
        {choice !== "extension" && hasOtherSettings(check)
          ? `${m.automation_check_other_settings({}, { locale })} `
          : null}
        {m.automation_check_manual_hint({}, { locale })}
      </FieldDescription>
    </>
  );
}

interface CheckOwner {
  /** `null` for a Loop, which has no agent. */
  agentName: string | null;
  workspaceId: string;
  profile: string;
}

/** Whose scripts and tools the check can use. */
function checkOwner(
  draft: AutomationFormDraft,
  form: AutomationFormModel,
  profile: string
): CheckOwner {
  return {
    agentName: form.does === "loop" ? null : draft.agent_name.trim(),
    workspaceId: form.effectiveScope === "workspace" ? (draft.workspace_id ?? "") : "",
    profile,
  };
}

function CheckKindFields({
  choice,
  check,
  owner,
  computerId,
  onChange,
}: {
  choice: AutomationCheckChoice;
  check: AutomationPrecheck;
  owner: CheckOwner;
  computerId?: ComputerId;
  onChange: (check: AutomationPrecheck) => void;
}) {
  const fields = { check, computerId, onChange };
  switch (choice) {
    case "script":
      return <CheckScriptFields {...fields} {...owner} />;
    case "http":
      return <CheckAddressFields {...fields} />;
    case "file":
      return <CheckFileFields check={check} onChange={onChange} />;
    case "mcp":
      return <CheckToolFields {...fields} {...owner} />;
    case "extension":
      return <ExtensionCheck kind={check.kind} />;
    default:
      return null;
  }
}

function ExtensionCheck({ kind }: { kind: string }) {
  const locale = useLocale();
  return (
    <Field>
      <FieldLabel htmlFor="automation-check-extension-kind">
        {m.automation_check_of_extension({}, { locale })}
      </FieldLabel>
      <Input
        aria-describedby="automation-check-extension-hint"
        className="font-mono text-form-label"
        id="automation-check-extension-kind"
        readOnly
        value={kind}
      />
      <FieldDescription id="automation-check-extension-hint">
        {m.automation_check_of_extension_hint({}, { locale })}
      </FieldDescription>
    </Field>
  );
}
