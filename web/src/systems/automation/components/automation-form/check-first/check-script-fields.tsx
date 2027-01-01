import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { SquareTerminal, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  NativeSelect,
  NativeSelectOption,
  Spinner,
} from "@compozy/ui";

import { useCheckScripts, type CheckScripts } from "../../../hooks/use-check-scripts";
import { checkText, patchCheckParams } from "../../../lib/automation-precheck";
import { PROJECT_CHECK_SCRIPTS } from "../../../lib/query-options";
import type { AutomationPrecheck } from "../../../types";
import type { ComputerId } from "@/lib/computer-scope";

interface CheckScriptFieldsProps {
  check: AutomationPrecheck;
  /** `null` for a Loop, whose scripts are in the project. */
  agentName: string | null;
  workspaceId: string;
  profile: string;
  computerId?: ComputerId;
  onChange: (check: AutomationPrecheck) => void;
}

/** The script and its approval. An approval is for the bytes that the person saw. */
export function CheckScriptFields({
  check,
  agentName,
  workspaceId,
  profile,
  computerId,
  onChange,
}: CheckScriptFieldsProps) {
  const locale = useLocale();
  const script = checkText(check, "script");
  const approved = checkText(check, "approved_digest");
  const scripts = useCheckScripts({ agentName, workspaceId, profile, computerId, script });
  const listed = script === "" || scripts.names.includes(script);
  const gone = !listed && !scripts.isLoading && !scripts.isError;
  // A list that did not load, or that lost the saved script, still names it.
  const options = listed ? scripts.names : [script, ...scripts.names];
  const waits = !gone && scripts.digest !== null && scripts.digest !== approved;

  return (
    <>
      <Field data-invalid={gone || undefined}>
        <FieldLabel htmlFor="automation-check-script">
          {m.automation_check_kind_script({}, { locale })}
        </FieldLabel>
        <NativeSelect
          aria-describedby="automation-check-script-hint"
          aria-invalid={gone || undefined}
          className="w-full"
          data-testid="automation-check-script"
          disabled={scripts.isLoading || options.length === 0}
          id="automation-check-script"
          onChange={event =>
            onChange(patchCheckParams(check, { script: event.target.value, approved_digest: "" }))
          }
          value={script}
        >
          <NativeSelectOption disabled value="">
            {m.automation_check_choose_script({}, { locale })}
          </NativeSelectOption>
          {options.map(name => (
            <NativeSelectOption key={name} value={name}>
              {name}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        {gone ? (
          <FieldError id="automation-check-script-hint">
            {m.automation_check_script_gone({ name: script }, { locale })}
          </FieldError>
        ) : (
          <FieldDescription id="automation-check-script-hint">
            <ScriptHint
              approved={scripts.digest !== null && !waits}
              noAgent={agentName === ""}
              scripts={scripts}
            />
          </FieldDescription>
        )}
      </Field>
      {scripts.isError ? (
        <ScriptsUnread onRetry={scripts.onRetry} />
      ) : waits ? (
        <ScriptApproval
          changed={approved !== ""}
          name={script}
          onApprove={() =>
            onChange(patchCheckParams(check, { approved_digest: scripts.digest ?? "" }))
          }
        />
      ) : null}
    </>
  );
}

/** One line under the list: what it waits for, or where the scripts are. */
function ScriptHint({
  scripts,
  noAgent,
  approved,
}: {
  scripts: CheckScripts;
  noAgent: boolean;
  approved: boolean;
}) {
  const locale = useLocale();
  if (scripts.isLoading) {
    return (
      <span className="inline-flex items-center gap-1.5">
        <Spinner className="size-3" />
        {m.automation_check_reading_scripts({}, { locale })}
      </span>
    );
  }
  if (noAgent) return m.automation_check_script_needs_agent({}, { locale });
  if (approved) return m.automation_check_script_approved({}, { locale });
  if (scripts.place === "agent") return m.automation_check_scripts_of_agent({}, { locale });
  return (
    <>
      {m.automation_check_scripts_of_project({}, { locale })}{" "}
      <code className="font-mono text-mono-id wrap-anywhere">{PROJECT_CHECK_SCRIPTS}</code>
    </>
  );
}

function ScriptsUnread({ onRetry }: { onRetry: () => void }) {
  const locale = useLocale();
  return (
    <Alert data-testid="automation-check-script-error" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{m.automation_check_script_unread({}, { locale })}</AlertTitle>
      <AlertActions>
        <Button onClick={onRetry} size="xs" type="button" variant="secondary">
          {m.automation_try_again({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}

function ScriptApproval({
  changed,
  name,
  onApprove,
}: {
  changed: boolean;
  name: string;
  onApprove: () => void;
}) {
  const locale = useLocale();
  const Icon = changed ? TriangleAlert : SquareTerminal;
  return (
    <Alert data-testid="automation-check-script-approval" variant={changed ? "warning" : undefined}>
      <Icon aria-hidden="true" className="size-4" />
      <AlertTitle>
        {changed
          ? m.automation_check_script_changed({}, { locale })
          : m.automation_check_script_approve_title({ name }, { locale })}
      </AlertTitle>
      <AlertDescription>
        {changed
          ? m.automation_check_script_changed_hint({}, { locale })
          : m.automation_check_script_approve_hint({}, { locale })}
      </AlertDescription>
      <AlertActions>
        <Button
          data-testid="automation-check-script-approve"
          onClick={onApprove}
          size="xs"
          type="button"
          variant="secondary"
        >
          {m.automation_check_approve({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}
