import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S5, S6 and S14 on one page: what it may do, whose requests it answers, and the exceptions. */
import { Settings2, Users, UsersRound } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  FormSection,
  Pill,
  RadioCardGroup,
  type RadioCardGroupOption,
} from "@compozy/ui";

import type { ProviderReviewer } from "@/systems/providers";

import type { PermissionRuleDraft } from "../../lib/agent-permission-rules";
import {
  agentPermissionLevels,
  agentReachText,
  followSettingsLabel,
  isAgentPermissionLevel,
  permissionLabel,
  ALWAYS_ON_DEFAULT_PERMISSION,
  type AgentPermissionLevel,
} from "../../lib/agent-permissions";
import type { AgentSessionApproval } from "../../lib/agent-settings-draft";
import type { AgentPayload } from "../../types";
import { EditorHead } from "./editor-head";
import { ReadOnlyNotice } from "./editor-states";
import { PermissionRulesSection } from "./permission-rules-section";
import { UnsavedDock } from "./unsaved-dock";

const EDITS_FILES = new Set<AgentPermissionLevel>(["approve-edits", "auto", "approve-all"]);

export interface AgentPermissionsViewProps {
  agent: AgentPayload;
  offer?: { accept: () => void; dismiss: () => void };
  /** The display name of the provider the agent resolves to. */
  providerName: string;
  /** `""` is nothing set; `null` is a stored value this version doesn't know. */
  level: AgentPermissionLevel | "" | null;
  legacyLevel?: string | null;
  sessionApproval: AgentSessionApproval;
  rules: readonly PermissionRuleDraft[];
  invalidRule: { id: string; message: string } | null;
  reviewer: ProviderReviewer;
  /** A running session asked for the reviewer and fell back. */
  degraded: boolean;
  /** The Settings level an on-demand agent follows when nothing is set. */
  settingsLevel?: string;
  readOnly: boolean;
  changes: number;
  saving: boolean;
  blocked?: string;
  onLevelChange: (level: AgentPermissionLevel | "") => void;
  onSessionApprovalChange: (approval: AgentSessionApproval) => void;
  onRulesChange: (rules: PermissionRuleDraft[]) => void;
  onSave: () => void;
  onDiscard: () => void;
}

function LevelNote({
  providerName,
  level,
  reviewer,
  degraded,
}: Pick<AgentPermissionsViewProps, "providerName" | "reviewer" | "degraded"> & {
  level: AgentPermissionLevel;
}) {
  const locale = useLocale();

  if (level === "auto" && reviewer === "unavailable") {
    return (
      <Alert data-testid="agent-permissions-no-reviewer" variant="warning">
        <AlertTitle>
          {m.agent_editors_no_reviewer({ provider: providerName }, { locale })}
        </AlertTitle>
        <AlertDescription>
          {m.agent_editors_fallback_mode(
            { mode: permissionLabel("approve-edits", locale) },
            { locale }
          )}
        </AlertDescription>
      </Alert>
    );
  }
  if (level === "auto" && degraded) {
    return (
      <Alert data-testid="agent-permissions-degraded" variant="warning">
        <AlertTitle>
          {m.agent_editors_the_reviewer_isnt_available_right_now({}, { locale })}
        </AlertTitle>
        <AlertDescription>
          {m.agent_editors_current_mode(
            { mode: permissionLabel("approve-edits", locale) },
            { locale }
          )}
        </AlertDescription>
      </Alert>
    );
  }
  return null;
}

/** The radio value for "Follow Settings", which stores no `permissions`. */
const FOLLOW_SETTINGS = "follow-settings";

function LevelGroup(props: AgentPermissionsViewProps & { alwaysOn: boolean }) {
  const locale = useLocale();

  const { agent, level, alwaysOn, readOnly, onLevelChange, settingsLevel } = props;
  const widerAccess = agent.workspace_access === "unrestricted";
  const settingsReach = agentReachText(settingsLevel, widerAccess, locale);
  const unset = level === "";
  const shown = alwaysOn && unset ? ALWAYS_ON_DEFAULT_PERMISSION : level;
  const selectedValue = unset && !alwaysOn ? FOLLOW_SETTINGS : shown;
  const follow: RadioCardGroupOption<string>[] = alwaysOn
    ? []
    : [
        {
          value: FOLLOW_SETTINGS,
          title: followSettingsLabel({}, { locale }),
          description:
            selectedValue === FOLLOW_SETTINGS
              ? settingsLevel
                ? [
                    m.agent_editors_uses_your_settings_right_now_permission_label(
                      { permission_label: String(permissionLabel(settingsLevel, locale)) },
                      { locale }
                    ),
                    settingsReach,
                  ]
                    .filter(Boolean)
                    .join(" ")
                : m.agent_editors_uses_your_settings({}, { locale })
              : undefined,
          icon: Settings2,
          "data-testid": "agent-permissions-level-settings",
        },
      ];
  const noModel = props.reviewer === "unavailable" || props.degraded;
  const levels: RadioCardGroupOption<string>[] = agentPermissionLevels(locale, {
    widerAccess,
    alwaysOn,
    noModel,
  }).map(option => ({
    value: option.value,
    title: option.label,
    description:
      selectedValue === option.value ||
      (alwaysOn && option.value === "auto" && (noModel || props.offer))
        ? option.description
        : undefined,
    icon: option.icon,
    "data-testid": `agent-permissions-level-${option.value}`,
    badge:
      alwaysOn && unset && option.value === ALWAYS_ON_DEFAULT_PERMISSION ? (
        <Pill size="sm" tone="neutral">
          {m.agent_editors_default({}, { locale })}
        </Pill>
      ) : !alwaysOn && option.value === "auto" && props.reviewer === "unavailable" ? (
        <Pill size="sm" tone="warning">
          {m.agent_editors_not_available({}, { locale })}
        </Pill>
      ) : undefined,
  }));
  return (
    <RadioCardGroup
      aria-label={m.agent_editors_permission_level({}, { locale })}
      className="flex flex-col"
      data-testid="agent-permissions-levels"
      disabled={readOnly}
      onValueChange={next => onLevelChange(isAgentPermissionLevel(next) ? next : "")}
      options={[...follow, ...levels]}
      value={selectedValue}
    />
  );
}

const REACH_OPTIONS = (
  locale: Locale
): readonly {
  value: "children" | "workspace";
  title: string;
  description: string;
  icon: typeof Users;
  testId: string;
}[] => [
  {
    value: "children",
    get title() {
      return m.agent_editors_only_its_own_sessions({}, { locale });
    },
    get description() {
      return m.agent_editors_it_can_approve_what_its_own_child_sessions({}, { locale });
    },
    icon: Users,
    testId: "agent-permissions-reach-children",
  },
  {
    value: "workspace",
    get title() {
      return m.agent_editors_any_session_it_can_reach({}, { locale });
    },
    get description() {
      return m.agent_editors_for_a_coordinator_you_trust_it_can_approve({}, { locale });
    },
    icon: UsersRound,
    testId: "agent-permissions-reach-workspace",
  },
];

function ReviewOffer({
  offer,
  readOnly,
  level,
  agent,
}: Pick<AgentPermissionsViewProps, "offer" | "readOnly" | "level" | "agent">) {
  const locale = useLocale();
  if (!offer || readOnly || level !== "approve-edits" || agent.kind !== "always_on") return null;
  return (
    <Alert variant="info">
      <AlertTitle>{m.agent_editors_policy_offer({}, { locale })}</AlertTitle>
      <AlertDescription>
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="secondary" onClick={offer.accept}>
            {m.agent_editors_policy_accept({}, { locale })}
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={offer.dismiss}>
            {m.agent_editors_policy_dismiss({}, { locale })}
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  );
}

function SessionApprovalSection({
  sessionApproval,
  readOnly,
  onSessionApprovalChange,
}: Pick<AgentPermissionsViewProps, "sessionApproval" | "readOnly" | "onSessionApprovalChange">) {
  const locale = useLocale();
  const reach = sessionApproval || "children";
  const reachOptions: RadioCardGroupOption<"children" | "workspace">[] = REACH_OPTIONS(locale).map(
    option => ({
      value: option.value,
      title: option.title,
      description: reach === option.value ? option.description : undefined,
      icon: option.icon,
      "data-testid": option.testId,
    })
  );
  return (
    <FormSection
      help={m.agent_editors_only_you_can_change_this_an_agent_cant({}, { locale })}
      title={m.agent_editors_whose_requests_can_it_answer({}, { locale })}
    >
      <RadioCardGroup
        aria-label={m.agent_editors_approval_reach({}, { locale })}
        className="flex flex-col"
        data-testid="agent-permissions-reach"
        disabled={readOnly}
        onValueChange={onSessionApprovalChange}
        options={reachOptions}
        value={reach}
      />
    </FormSection>
  );
}

export function AgentPermissionsView(props: AgentPermissionsViewProps) {
  const locale = useLocale();

  const { agent, level, legacyLevel, readOnly } = props;
  const alwaysOn = agent.kind === "always_on";
  const effective = level === "" && alwaysOn ? ALWAYS_ON_DEFAULT_PERMISSION : level;
  const levelHelp =
    effective && EDITS_FILES.has(effective)
      ? m.agent_editors_applies_to_new_sessions_with_this_agent_because({}, { locale })
      : m.agent_editors_applies_to_new_sessions_with_this_agent_child({}, { locale });
  return (
    <div className="flex min-w-0 flex-col gap-6 py-2" data-testid="agent-permissions-page">
      <EditorHead
        agent={agent}
        subtitle={m.agent_editors_choose_how_much_it_can_do_without_you({}, { locale })}
        title={m.agent_editors_permissions({}, { locale })}
      />
      {readOnly ? <ReadOnlyNotice agent={agent} /> : null}
      {/* The sections carry their own rule and space, so no gap goes between them. */}
      <div className="flex min-w-0 flex-col">
        <FormSection
          help={levelHelp}
          title={m.agent_editors_what_can_it_do_on_its_own({}, { locale })}
        >
          {legacyLevel ? (
            <p className="text-small-body text-warning" data-testid="agent-permissions-legacy">
              {m.agent_editors_legacy_mode({ mode: legacyLevel }, { locale })}
            </p>
          ) : null}
          <ReviewOffer agent={agent} level={effective} readOnly={readOnly} offer={props.offer} />
          <LevelGroup {...props} alwaysOn={alwaysOn} />
          {effective && !alwaysOn ? (
            <LevelNote
              degraded={props.degraded}
              level={effective}
              providerName={props.providerName}
              reviewer={props.reviewer}
            />
          ) : null}
        </FormSection>
        {alwaysOn ? (
          <SessionApprovalSection
            sessionApproval={props.sessionApproval}
            readOnly={readOnly}
            onSessionApprovalChange={props.onSessionApprovalChange}
          />
        ) : null}
        <PermissionRulesSection
          invalid={props.invalidRule}
          onChange={props.onRulesChange}
          readOnly={readOnly}
          rules={props.rules}
        />
      </div>
      {readOnly ? null : (
        <UnsavedDock
          blocked={props.blocked}
          count={props.changes}
          onDiscard={props.onDiscard}
          onSave={props.onSave}
          saving={props.saving}
        />
      )}
    </div>
  );
}
