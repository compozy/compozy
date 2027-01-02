import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";

import { Field, FieldDescription, FieldLabel, Input } from "@compozy/ui";

import { useCheckScripts } from "../../../hooks/use-check-scripts";
import { useCheckSecrets, useCheckTools } from "../../../hooks/use-check-sources";
import { checkText, type AutomationCheckChoice } from "../../../lib/automation-precheck";
import type { AutomationPrecheck } from "../../../types";
import { CheckScriptFields } from "./check-script-fields";
import { CheckAddressFields, CheckFileFields, CheckToolFields } from "./check-source-fields";
import type { ComputerId } from "@/lib/computer-scope";

export interface CheckOwner {
  /** `null` for a Loop, which has no agent. */
  agentName: string | null;
  workspaceId: string;
  profile: string;
}

interface CheckSourceProps {
  check: AutomationPrecheck;
  owner: CheckOwner;
  computerId?: ComputerId;
  /** A change of the computer removed the secret or the confirmation of this check. */
  cleared: boolean;
  onChange: (check: AutomationPrecheck) => void;
}

/** The fields of one kind, with the lists that the kind reads. */
export function CheckKindFields({
  choice,
  ...props
}: CheckSourceProps & { choice: AutomationCheckChoice }) {
  switch (choice) {
    case "script":
      return <ScriptSource {...props} />;
    case "http":
      return <AddressSource {...props} />;
    case "file":
      return <CheckFileFields check={props.check} onChange={props.onChange} />;
    case "mcp":
      return <ToolSource {...props} />;
    case "extension":
      return <ExtensionCheck kind={props.check.kind} />;
    default:
      return null;
  }
}

function ScriptSource({ check, owner, computerId, onChange }: CheckSourceProps) {
  const scripts = useCheckScripts({ ...owner, computerId, script: checkText(check, "script") });
  return (
    <CheckScriptFields
      agentName={owner.agentName}
      check={check}
      onChange={onChange}
      scripts={scripts}
    />
  );
}

function AddressSource({ check, cleared, computerId, onChange }: CheckSourceProps) {
  const secrets = useCheckSecrets(computerId);
  return (
    <CheckAddressFields check={check} cleared={cleared} onChange={onChange} secrets={secrets} />
  );
}

function ToolSource({ check, cleared, owner, computerId, onChange }: CheckSourceProps) {
  const choices = useCheckTools({ ...owner, computerId });
  return <CheckToolFields check={check} choices={choices} cleared={cleared} onChange={onChange} />;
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
