import { useState } from "react";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription } from "@compozy/ui";

import { useSettingsGeneral } from "@/systems/settings";

import { useAgentSessions } from "../../hooks/use-agent-sessions";
import { useAgentSettingsPage } from "../../hooks/use-agent-settings-page";
import { usePermissionsProvider } from "../../hooks/use-permissions-provider";
import {
  invalidPermissionRule,
  permissionRuleErrorFromDaemon,
} from "../../lib/agent-permission-rules";
import {
  hasDegradedRunningSession,
  nextSessionApproval,
  permissionsPageBlocked,
  permissionsPageChanges,
} from "../../lib/agent-permissions-page";
import {
  buildSettingsDraftFromAgent,
  type AgentSettingsDraft,
} from "../../lib/agent-settings-draft";
import type { AgentEditorProps } from "./agent-what-it-does-editor";
import { EditorLoading } from "./editor-states";
import { AgentPermissionsView } from "./permissions-view";

function reviewOfferKey(
  agent: AgentEditorProps["agent"],
  workspace: AgentEditorProps["workspace"],
  destination: string
) {
  return (
    "compozy:auto-review:" +
    JSON.stringify([
      destination,
      agent.layer ?? agent.origin,
      agent.origin === "workspace" || agent.layer === "project" ? workspace : null,
      agent.name,
    ])
  );
}

function canOfferReview(
  agent: AgentEditorProps["agent"],
  level: AgentSettingsDraft["permissions"],
  readOnly: boolean,
  dirty: boolean
) {
  return (
    agent.kind === "always_on" && !readOnly && !dirty && (level === "" || level === "approve-edits")
  );
}

function offerDismissed(key: string) {
  try {
    return window.localStorage.getItem(key) === "1";
  } catch {
    return false;
  }
}

/** S5, S6, S14: the agent's Permissions page, saved through the same definition update. */
export function AgentPermissionsEditor({ agent, workspace, readOnly }: AgentEditorProps) {
  const locale = useLocale();

  const page = useAgentSettingsPage({ name: agent.name, section: "runtime" });
  const provider = usePermissionsProvider(agent, workspace);
  const [dismissed, setDismissed] = useState<string | null>(null);
  const offerKey = reviewOfferKey(agent, workspace, page.destination);
  const settings = useSettingsGeneral();
  const { sessions } = useAgentSessions(workspace, agent.name);
  const draft = page.draft;
  if (!draft) return <EditorLoading label={m.agent_editors_loading_permissions({}, { locale })} />;

  const baseline = buildSettingsDraftFromAgent(page.agent ?? agent);
  const showOffer =
    canOfferReview(agent, baseline.permissions, readOnly, page.dirty) &&
    dismissed !== offerKey &&
    !offerDismissed(offerKey);
  const invalidRule = invalidPermissionRule(draft.permissionRules, locale);
  return (
    <>
      {page.error ? (
        <Alert data-testid="agent-permissions-error" variant="destructive">
          <AlertDescription>{page.error}</AlertDescription>
        </Alert>
      ) : null}
      <AgentPermissionsView
        {...provider}
        agent={agent}
        offer={
          showOffer
            ? {
                accept: () => {
                  page.patchDraft({ permissions: "auto", legacyPermissions: null });
                  page.onSave();
                },
                dismiss: () => {
                  setDismissed(offerKey);
                  try {
                    window.localStorage.setItem(offerKey, "1");
                  } catch {
                    // Keep the choice for this editor when the browser blocks storage.
                  }
                },
              }
            : undefined
        }
        blocked={permissionsPageBlocked(draft, page.saveBlocked, page.saveBlockedCaption, locale)}
        changes={permissionsPageChanges(draft, baseline)}
        degraded={hasDegradedRunningSession(sessions)}
        // A local problem blocks Save; a daemon refusal of a row is shown on that row.
        invalidRule={
          invalidRule ?? permissionRuleErrorFromDaemon(page.error, draft.permissionRules, locale)
        }
        legacyLevel={draft.legacyPermissions}
        level={draft.permissions}
        onDiscard={page.onDiscard}
        onLevelChange={level => page.patchDraft({ permissions: level, legacyPermissions: null })}
        onRulesChange={rules => page.patchDraft({ permissionRules: rules })}
        onSave={page.onSave}
        onSessionApprovalChange={approval =>
          page.patchDraft({ sessionApproval: nextSessionApproval(approval, baseline) })
        }
        readOnly={readOnly}
        rules={draft.permissionRules}
        saving={page.phase === "saving"}
        sessionApproval={draft.sessionApproval}
        settingsLevel={
          agent.kind === "always_on" ? undefined : settings.data?.config.permissions.mode
        }
      />
      {page.unsavedGuardDialog}
    </>
  );
}
