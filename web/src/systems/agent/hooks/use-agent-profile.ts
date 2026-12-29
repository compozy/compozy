import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";

import { useRelativeTick } from "@compozy/ui";

import { notifyUser } from "@/lib/user-feedback";
import {
  PROFILE_IDENTITY_SWATCHES,
  usePinnedProfile,
  useProfileReadScope,
} from "@/systems/profiles";
import {
  getSessionDisplayTitle,
  useSessionCreateActions,
  useSignedOutProviders,
  type SessionPayload,
} from "@/systems/session";
import { useActiveWorkspace } from "@/systems/workspace";

import { agentAppearanceFromPayload } from "../lib/agent-appearance";
import { agentIdentityPatchPayload, type AgentIdentityPatch } from "../lib/agent-create-identity";
import { isOrphanAgent } from "../lib/agent-instance-wire";
import { GLOBAL_SCOPE, type AgentInstanceCapacity } from "../lib/agent-instance";
import { appearanceToSave, looksInUseOf } from "../lib/agent-look-model";
import { formatAgentOwner, isAgentReadOnly } from "../lib/agent-ownership";
import {
  agentActivityView,
  agentBehaviorSummary,
  agentCanResume,
  agentHeadline,
  agentToolsSummary,
  type AgentEditorPage,
  type AgentProfilePanel,
} from "../lib/agent-profile";
import { agentPermissionSummary } from "../lib/agent-permissions";
import { agentFindings } from "../lib/agent-reports";
import { buildSettingsDraftFromAgent, buildUpdateAgentParams } from "../lib/agent-settings-draft";
import {
  agentAddablePlaces,
  agentOverallState,
  agentPlaceFromInstance,
  type AgentTeamPlace,
} from "../lib/agent-team";
import { formatRelativeClock } from "../lib/agent-time";
import {
  agentActivityOptions,
  agentInstanceReportsOptions,
  agentTeamOptions,
} from "../lib/query-options";
import { isAgentSessionFailure } from "../lib/session-status";
import type { AgentPayload } from "../types";
import type { AgentWorkItem } from "../components/agent-profile/agent-profile-work";
import type { AgentHeroIdentity } from "../components/agent-profile/agent-profile-hero";
import type { AgentAddPlaceActions } from "../components/agent-team/agent-team-parts";
import {
  useAgentInstanceActions,
  useAgentInstanceCapacity,
  useAgentDefinitionInstances,
} from "./use-agent-instances";
import { useSetAgentInstanceSkillAutoApprove } from "./use-agent-instance-skill-auto-approve";
import { useAgentIdentityCatalog } from "./use-agent-identity";
import { useAgentRuntimeEditor } from "./use-agent-runtime-editor";
import { useAgentSessions } from "./use-agent-sessions";
import { useAgentWindowScope } from "./use-agent-window-scope";
import { useUpdateAgent } from "./use-agents";

const ACTIVITY_DAYS = 30;
const WORK_SHOWN = 5;

function workItem(
  session: SessionPayload,
  agentLabel: string,
  now: number,
  locale: Locale = getLocale()
): AgentWorkItem {
  const failed = isAgentSessionFailure(session);
  return {
    id: session.id,
    title: getSessionDisplayTitle(session, () => agentLabel),
    detail: failed
      ? m.agent_didnt_finish({}, { locale })
      : session.state === "active"
        ? m.agent_still_going({}, { locale })
        : m.agent_finished({}, { locale }),
    when: formatRelativeClock(session.updated_at, now, locale) ?? "",
    tone: failed ? "destructive" : session.state === "active" ? "neutral" : "success",
  };
}

function useFindings(places: readonly AgentTeamPlace[]) {
  const locale = useLocale();

  const results = useQueries({
    queries: places.map(place => agentInstanceReportsOptions(place.instance)),
  });
  const reports = places.flatMap((place, index) =>
    (results[index]?.data ?? []).map(report => ({ place, report }))
  );
  const now = useRelativeTick(reports.map(({ report }) => report.created_at).join());
  return agentFindings(reports, now, locale);
}

function useAddPlace(agent: AgentPayload, capacity: AgentInstanceCapacity): AgentAddPlaceActions {
  const locale = useLocale();

  const navigate = useNavigate();
  const { workspaces } = useActiveWorkspace();
  const actions = useAgentInstanceActions();
  const { destination } = useProfileReadScope();
  const { data: team } = useQuery(agentTeamOptions("", destination));
  const scopes = team?.find(
    item => item.name === agent.name && item.definition_digest === agent.definition_digest
  )?.scopes;
  const places = [{ id: GLOBAL_SCOPE, name: m.agent_user({}, { locale }) }, ...workspaces];
  return {
    places: scopes ? agentAddablePlaces(places, scopes) : places,
    capacity,
    signedOut: useSignedOutProviders(),
    onAdd: (agent, place) => actions.add({ agent, workspace: place }),
    onSignIn: () => void navigate({ to: "/settings/providers" }),
  };
}

function useIdentitySave(agent: AgentPayload) {
  const locale = useLocale();

  const update = useUpdateAgent();
  const { destination } = useProfileReadScope();
  const { workspace, projectId } = useAgentWindowScope();
  return (patch: AgentIdentityPatch) => {
    const params = buildUpdateAgentParams(buildSettingsDraftFromAgent(agent), projectId, locale);
    if (!params) {
      notifyUser({
        message: m.agent_this_agents_setup_needs_fixing_before_it_can({}, { locale }),
        tone: "error",
      });
      return;
    }
    update.mutate(
      {
        name: agent.name,
        profile: destination,
        cacheWorkspace: workspace,
        params: {
          ...params,
          agent: {
            ...params.agent,
            ...agentIdentityPatchPayload(
              patch.appearance
                ? { ...patch, appearance: appearanceToSave(agent, patch.appearance) }
                : patch,
              PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value)
            ),
          },
        },
      },
      {
        onError: error =>
          notifyUser({
            message:
              error instanceof Error
                ? error.message
                : m.agent_couldnt_save_this_agent({}, { locale }),
            tone: "error",
          }),
      }
    );
  };
}

function checkInsSummary(places: readonly AgentTeamPlace[], locale: Locale = getLocale()) {
  const on = places.filter(place => place.instance.checks_enabled).length;
  if (on === 0) return m.agent_off({}, { locale });
  return (on === 1 ? m.agent_active_projects_one : m.agent_active_projects_many)(
    {
      count: on.toLocaleString(locale),
    },
    { locale }
  );
}

/** The profile's view model: one agent, its live places, and what they've done. */
export function useAgentProfile(input: {
  agent: AgentPayload;
  panel: AgentProfilePanel | null;
  setPanel: (panel: AgentProfilePanel | null) => void;
  active: number;
  memorySummary: string;
}) {
  const locale = useLocale();

  const { agent, panel, setPanel, active } = input;
  const navigate = useNavigate();
  const { workspaces } = useActiveWorkspace();
  const { destination } = useProfileReadScope();
  const { workspace, projectId, bindingSearch } = useAgentWindowScope();
  const { openForAgent } = useSessionCreateActions();
  // New session is the shell's dialog, outside the window's pin: hand it the agent's profile.
  const pinned = usePinnedProfile();
  const instances = useAgentDefinitionInstances(agent);
  const capacity = useAgentInstanceCapacity();
  const actions = useAgentInstanceActions();
  const names = new Map(workspaces.map(item => [item.id, item.name]));
  const places = instances.flatMap(instance =>
    instance.agent_name === agent.name ? [agentPlaceFromInstance(instance, names, locale)] : []
  );
  const alwaysOn = agent.kind === "always_on" || places.length > 0;
  const state = agentOverallState({ active, kind: alwaysOn ? "always_on" : "on_demand", places });
  const activityQuery = useQuery(
    agentActivityOptions(agent.name, ACTIVITY_DAYS, workspace, destination)
  );
  // `undefined` while loading, `null` when no route answers: the two say different things.
  const activity = activityQuery.isSuccess ? activityQuery.data : undefined;
  const { sessions } = useAgentSessions(workspace, agent.name);
  const findings = useFindings(alwaysOn ? places : []);
  const recent = sessions.slice(0, WORK_SHOWN);
  const now = useRelativeTick(recent.map(session => session.updated_at).join());
  const work = recent.map(session => workItem(session, agent.label, now, locale));
  const catalog = useAgentIdentityCatalog({ workspace, profile: destination });
  const packageOwned = isAgentReadOnly(agent);
  const readOnly = packageOwned || isOrphanAgent(agent);
  const identity: AgentHeroIdentity = {
    name: agent.name,
    label: agent.label,
    description: agent.description ?? "",
    appearance: agentAppearanceFromPayload(agent.resolved_appearance, agent.name),
    hasBody: agent.kind === "always_on",
    looksInUse: looksInUseOf(catalog, agent.name),
    provider: agent.provider || null,
    alwaysOn,
    readOnly,
    ...(packageOwned ? { owner: formatAgentOwner(agent, locale) } : {}),
  };
  const openSessionById = (id: string) =>
    void navigate({ to: "/agents/$name/sessions/$id", params: { name: agent.name, id } });
  const openSession = async (place: AgentTeamPlace) => {
    const current = place.instance.main_session_id
      ? place.instance
      : await actions.ensureMain(place.instance).catch(() => null);
    if (current?.main_session_id) openSessionById(current.main_session_id);
  };
  const saveIdentity = useIdentitySave(agent);
  const model = useAgentRuntimeEditor({ agent });
  const autoApprove = useSetAgentInstanceSkillAutoApprove();
  return {
    identity,
    places,
    state,
    panel,
    setPanel,
    activity,
    findings,
    work,
    diagnostics: agent.diagnostics ?? [],
    headline: agentHeadline({ alwaysOn, active, places, state }, locale),
    fresh:
      work.length === 0 &&
      findings.length === 0 &&
      (activity ? agentActivityView(activity, ACTIVITY_DAYS, locale).empty : false),
    capacity,
    add: useAddPlace(agent, capacity),
    newSessionDisabled: projectId === null,
    model,
    summaries: {
      behavior: agentBehaviorSummary(agent, locale),
      checkIns: checkInsSummary(places, locale),
      memory: input.memorySummary,
      tools: agentToolsSummary(agent, locale),
      permissions: agentPermissionSummary(agent, locale),
    },
    placeActions: {
      onOpen: (place: AgentTeamPlace) => void openSession(place),
      onToggle: (place: AgentTeamPlace) =>
        place.instance.state === "paused"
          ? actions.resume(place.instance)
          : actions.pause(place.instance),
      onArchive: (place: AgentTeamPlace) => actions.archive(place.instance),
      onSkillAutoApprove: (place: AgentTeamPlace, enabled: boolean) =>
        autoApprove.mutate({ instance: place.instance, enabled }),
      savingSkillAutoApprove: autoApprove.pendingInstanceIds,
    },
    onResumeAll: () => {
      for (const place of places) {
        if (place.instance.state === "paused" && agentCanResume(place.pauseReason)) {
          actions.resume(place.instance);
        }
      }
    },
    onSaveIdentity: saveIdentity,
    onNewSession: () => openForAgent(agent.name, pinned ? { profile: pinned } : {}),
    onOpenSession: openSessionById,
    onOpenFinding: (finding: { sessionId?: string | null }) => {
      if (finding.sessionId) openSessionById(finding.sessionId);
    },
    onOpenWhere: () =>
      void navigate({
        to: "/agents/$name/$page",
        params: { name: agent.name, page: "where" },
        search: bindingSearch,
      }),
    onOpenEditor: (page: AgentEditorPage) =>
      void navigate({
        to: "/agents/$name/$page",
        params: { name: agent.name, page },
        search: bindingSearch,
      }),
  };
}

export type UseAgentProfile = ReturnType<typeof useAgentProfile>;
