import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle } from "@compozy/ui/icons";

import { Alert, AlertDescription, Field, FieldLabel, RadioCardGroup } from "@compozy/ui";

import { agentWorkspaceAccessCopy } from "../lib/agent-access-copy";
import { agentReachText } from "../lib/agent-permissions";
import {
  agentWorkspaceAccessEditable,
  type AgentSettingsDraft,
  type AgentWorkspaceAccess,
} from "../lib/agent-settings-draft";

export interface AgentSettingsWorkspaceAccessFieldProps {
  draft: AgentSettingsDraft;
  /** The level the agent runs at; absent when it is not known. */
  level?: string;
  disabled: boolean;
  readOnly: boolean;
  onPatch: (patch: Partial<AgentSettingsDraft>) => void;
}

/**
 * The per-agent workspace grant (USW S6). Unrestricted shows an inline warning
 * and saves without an extra dialog; definitions from a marketplace or an
 * extension never carry the grant, so the field is read-only with a note.
 * Full access has no limit to remove, so only its reach shows; the stored grant stays.
 */
export function AgentSettingsWorkspaceAccessField({
  draft,
  level,
  disabled,
  readOnly,
  onPatch,
}: AgentSettingsWorkspaceAccessFieldProps) {
  const locale = useLocale();
  const copy = agentWorkspaceAccessCopy(locale);
  const options: { value: AgentWorkspaceAccess; copy: { title: string; description: string } }[] = [
    { value: "", copy: copy.default },
    { value: "unrestricted", copy: copy.unrestricted },
  ];

  const editable = agentWorkspaceAccessEditable(draft);
  const reach = agentReachText(level, draft.workspaceAccess === "unrestricted", locale);
  const reachLine = reach ? (
    <p
      className="text-small-body text-muted-foreground"
      data-testid="agent-settings-workspace-access-reach"
    >
      {reach}
    </p>
  ) : null;
  if (level === "approve-all") return reachLine;
  return (
    <Field data-testid="agent-settings-workspace-access">
      <FieldLabel id="agent-settings-workspace-access-label">{copy.label}</FieldLabel>
      <RadioCardGroup
        aria-labelledby="agent-settings-workspace-access-label"
        className="grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))]"
        disabled={disabled}
        onValueChange={workspaceAccess => onPatch({ workspaceAccess })}
        options={options.map(option => ({
          value: option.value,
          title: option.copy.title,
          description: option.copy.description,
          "data-testid": `agent-settings-workspace-access-${option.value || "default"}`,
        }))}
        readOnly={readOnly || !editable}
        value={draft.workspaceAccess}
      />
      {reachLine}
      {!editable ? (
        <p
          className="text-small-body text-muted-foreground"
          data-testid="agent-settings-workspace-access-readonly"
        >
          {copy.readOnlyNote}
        </p>
      ) : draft.workspaceAccess === "unrestricted" ? (
        <Alert data-testid="agent-settings-workspace-access-warning" variant="warning">
          <AlertTriangle aria-hidden="true" className="size-4" />
          <AlertDescription>{copy.warning}</AlertDescription>
        </Alert>
      ) : null}
    </Field>
  );
}
