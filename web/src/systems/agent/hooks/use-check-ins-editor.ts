import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import { toast } from "@compozy/ui";

import { useProfileReadScope } from "@/systems/profiles";

import { agentInstanceResumeBlocked, agentPauseCopy } from "../lib/agent-instance";
import { checkInActivity, checkInStanding, slowedMinutes } from "../lib/agent-check-in-activity";
import {
  HOW_OFTEN,
  checkInsFromPayload,
  composeCheckInsFile,
  countCheckInChanges,
  floorStop,
  hourInZone,
  parseCheckInsFile,
  previewNextCheckIn,
  scheduledNextCheckIn,
  weekdayInZone,
} from "../lib/agent-check-in-form";
import { countAuthorityChanges } from "../lib/agent-check-in-authority";
import type { CheckInSource } from "../lib/agent-check-in-sources";
import { fileProblem } from "../lib/agent-frontmatter";
import { agentHeartbeatOptions } from "../lib/query-options";
import type { AgentHeartbeatPayload, AgentInstancePayload, AgentPayload } from "../types";
import { buildAuthoredFileResourceKey } from "./use-agent-authored-file-editor";
import { usePutAgentHeartbeat, useValidateAgentHeartbeat } from "./use-agent-heartbeat";
import {
  useAgentInstanceDayCheckIns,
  useAgentInstanceQuietDay,
  useReadPreview,
  useSetAgentInstanceChecks,
  useSetAgentInstanceDailyBudget,
  useTryCheck,
} from "./use-agent-instance-checks";
import { useCheckInControls } from "./use-check-in-controls";
import { useAgentInstanceSchedules } from "./use-agent-instance-schedules";
import { useAgentInstanceActions, useAgentDefinitionInstances } from "./use-agent-instances";
import { useEditorDocument } from "./use-editor-document";
import { useApproveHeartbeatScript, useHeartbeatSourceCatalogQuery } from "./use-heartbeat-sources";
import { useCheckInAuthority, type CheckInAuthorityModel } from "./use-check-in-authority";
import { useMinuteClock } from "./use-minute-clock";

function matchesWorkspace(instance: AgentInstancePayload, workspace: string | null) {
  if (workspace === null) return false;
  return workspace === "@user" ? instance.workspace_id === "" : instance.workspace_id === workspace;
}

function pickInstance(
  instances: readonly AgentInstancePayload[],
  placeId: string | null,
  workspace: string | null
): AgentInstancePayload | null {
  if (placeId) return instances.find(item => item.id === placeId) ?? null;
  // The route selects the authored definition; its placements may be in other projects.
  return instances.find(item => matchesWorkspace(item, workspace)) ?? instances[0] ?? null;
}

function useCheckInsDocument(
  agent: AgentPayload,
  workspace: string | null,
  payload: AgentHeartbeatPayload,
  confirmSave: CheckInAuthorityModel["confirmSave"]
) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const { destination } = useProfileReadScope();
  const put = usePutAgentHeartbeat();
  const validate = useValidateAgentHeartbeat();
  const scope = { name: agent.name, cacheWorkspace: workspace, profile: destination };
  const selector = workspace ? { workspace_id: workspace } : {};

  const saved = checkInsFromPayload(payload).form.authority;

  /** The digest to approve with this save: only one the operator saw and confirmed. */
  const approval = async (body: string) => {
    // A save that leaves the block as it was asks nothing; the daemon keeps its approval.
    const parsed = parseCheckInsFile(body, { defaultStop: 0, timezone: "UTC" });
    if (!parsed.block && countAuthorityChanges(parsed.settings.authority, saved) === 0) {
      return undefined;
    }
    const candidate = await validate
      .mutateAsync({ ...scope, params: { body, ...selector } })
      .then(result => result.authority)
      .catch(() => undefined);
    return (await confirmSave(candidate)) ? candidate?.digest : undefined;
  };

  return useEditorDocument({
    resourceKey: buildAuthoredFileResourceKey(workspace, agent.name, "heartbeat", destination),
    snapshot: checkInsFromPayload(payload),
    compose: composeCheckInsFile,
    countChanges: countCheckInChanges,
    savedCopy: m.agent_editors_saved({}, { locale }),
    validate: async body => {
      const result = await validate.mutateAsync({ ...scope, params: { body, ...selector } });
      return result.valid
        ? undefined
        : (fileProblem(result.diagnostics, locale) ??
            m.agent_editors_fix_the_file_to_save({}, { locale }));
    },
    write: async (body, expected_digest) => {
      const approve = await approval(body);
      const result = await put.mutateAsync({
        ...scope,
        params: {
          body,
          expected_digest,
          ...selector,
          ...(approve ? { approve_authority_sha256: approve } : {}),
        },
      });
      return checkInsFromPayload(result.heartbeat);
    },
    reread: async () =>
      checkInsFromPayload(
        await queryClient.fetchQuery({
          ...agentHeartbeatOptions(agent.name, workspace, destination),
          staleTime: 0,
        })
      ),
  });
}

/** Everything the page says about the agent's standing; no instance reads as off and nowhere. */
function instanceFacts(
  instance: AgentInstancePayload | null,
  interval: number,
  locale: Locale = getLocale()
) {
  if (!instance) {
    return {
      standing: "off" as const,
      never: false,
      on: false,
      pauseCopy: undefined,
      resumeBlocked: false,
      failedInARow: 0,
      slowedBy: null,
    };
  }
  const standing = checkInStanding(instance, interval);
  return {
    standing,
    /** Never checked in and still off: the page leads with turning it on. */
    never: standing === "off" && !instance.last_wake_at,
    on: instance.checks_enabled ?? false,
    pauseCopy: agentPauseCopy(instance, locale) || undefined,
    resumeBlocked: agentInstanceResumeBlocked(instance),
    failedInARow: instance.failure_streak ?? 0,
    slowedBy: slowedMinutes(instance, interval),
  };
}

/**
 * What can read into check-ins, and the edits to the file's `context.sources`. Adding or editing
 * writes the file through the editor's save; removing waits in the unsaved changes.
 */
function useCheckInSources(
  agent: AgentPayload,
  workspace: string | null,
  document: ReturnType<typeof useCheckInsDocument>,
  enabled: boolean,
  openScript: ((path: string) => void) | undefined
) {
  const { destination } = useProfileReadScope();
  const query = useHeartbeatSourceCatalogQuery(agent.name, workspace, destination, enabled);
  const approve = useApproveHeartbeatScript(agent.name, workspace, destination);
  const navigate = useNavigate();
  const catalog = query.data ?? null;
  const { form } = document;
  return {
    catalog,
    actions: {
      catalogState: query.isError
        ? ("error" as const)
        : catalog
          ? ("ready" as const)
          : ("loading" as const),
      retryCatalog: () => void query.refetch(),
      /** Writes `source` in place of `replacing`, or at the end. */
      save: (source: CheckInSource, replacing?: string) => {
        const next = replacing
          ? form.sources.map(item => (item.id === replacing ? source : item))
          : [...form.sources, source];
        document.setForm({ ...form, sources: next });
        void document.save();
      },
      remove: (id: string) =>
        document.setForm({ ...form, sources: form.sources.filter(item => item.id !== id) }),
      approve: (script: string, sha256: string) => approve.mutate({ script, sha256 }),
      /** The script an approval is on its way for. */
      approving: approve.isPending ? (approve.variables?.script ?? null) : null,
      openExtensions: () => void navigate({ to: "/settings/extensions" }),
      /** Opens a script in the operator's editor; absent where the shell can't. */
      openScript,
    },
  };
}

export type CheckInSourceActions = ReturnType<typeof useCheckInSources>["actions"];

/** The Heartbeat page's file, plus how the agent stands in the project picked on the page. */
export function useCheckInsEditor(
  agent: AgentPayload,
  workspace: string | null,
  payload: AgentHeartbeatPayload,
  readOnly: boolean,
  openScript?: (path: string) => void
) {
  const locale = useLocale();

  const { destination } = useProfileReadScope();
  const authority = useCheckInAuthority(
    agent.name,
    workspace,
    destination,
    payload.authority,
    !readOnly
  );
  const document = useCheckInsDocument(agent, workspace, payload, authority.confirmSave);
  const sources = useCheckInSources(
    agent,
    workspace,
    document,
    // Titles need it when the file has sources; Add needs its kinds and limit when editable.
    document.form.sources.length > 0 || !readOnly,
    openScript
  );

  const navigate = useNavigate();
  const instances = useAgentDefinitionInstances(agent);
  const [placeId, setPlaceId] = useState<string | null>(null);
  const instance = pickInstance(instances, placeId, workspace);

  const [limit, setLimit] = useState(false);
  const [fresh, setFresh] = useState(false);
  const now = useMinuteClock();
  const checkIns = useAgentInstanceDayCheckIns(instance);
  const quiet = useAgentInstanceQuietDay(instance, now.getTime());
  const setChecks = useSetAgentInstanceChecks();
  const setDailyBudget = useSetAgentInstanceDailyBudget();
  const { resume } = useAgentInstanceActions();
  const controls = useCheckInControls(instance);
  const tryCheck = useTryCheck(instance);
  const readPreview = useReadPreview(instance);
  const schedules = useAgentInstanceSchedules(agent.name, instance);

  const floor = floorStop(payload.config_provenance?.subset.min_interval);
  const settings = { ...document.form, stop: Math.max(document.form.stop, floor) };
  const interval = HOW_OFTEN[settings.stop]!.minutes;
  const facts = instanceFacts(instance, interval, locale);
  const nowHour = hourInZone(now, settings.timezone);
  const todayWeekday = weekdayInZone(now, settings.timezone);
  const scheduled =
    document.changes === 0 && !fresh && instance?.next_wake_at
      ? scheduledNextCheckIn(instance.next_wake_at, now, locale)
      : null;

  const openRuntimeSettings = () => {
    void navigate({
      to: "/agents/$name",
      params: { name: agent.name },
      search: workspace ? { workspace } : {},
    });
  };

  const turnOn = (on: boolean) => {
    if (!instance) return;
    setChecks.mutate({ instance, enabled: on });
    if (!on) return;
    setFresh(true);
    // No file already allows checks on the config's timer, so only a file saying no needs a write.
    const { baseline, form } = document;
    if (readOnly || baseline.block || baseline.missing || form.kept.enabled) return;
    document.setForm({ ...form, kept: { ...form.kept, enabled: true } });
    void document.save();
  };

  return {
    document,
    settings,
    floor,
    limit,
    setLimit,
    readOnly,
    nowHour,
    instance,
    places: instances,
    setPlace: setPlaceId,
    ...facts,
    nowhere: instance === null,
    paused: facts.standing === "paused" || facts.standing === "failed",
    next: scheduled ?? previewNextCheckIn(settings, nowHour, fresh, todayWeekday, locale),
    activity:
      checkIns === null ? null : checkInActivity(checkIns, now, locale, quiet.read?.history_from),
    quiet,
    tryCheck,
    readPreview,
    schedules,
    saveDailyBudget: async (dailyBudget: { tokens?: number | null; usd?: number | null }) => {
      if (!instance) return null;
      return setDailyBudget.mutateAsync({ instance, dailyBudget });
    },
    controls,
    openRoleSettings: () => void navigate({ to: "/settings/roles" }),
    resumeMonthly: () => {
      if (instance) resume(instance);
    },
    savingDailyBudget: setDailyBudget.isPending,
    openRuntimeSettings,
    catalog: sources.catalog,
    authority: {
      ...authority,
      /** The daemon's warnings about write selectors, such as one that matches no write tool. */
      writeWarnings: (payload.diagnostics ?? []).flatMap(item =>
        item.field === "check_ins.allow_writes" ? [item.message] : []
      ),
    },
    sources: sources.actions,
    /** The minute clock the page reads relative times against. */
    now,
    turnOn,
    resume: () => {
      if (!instance) return;
      resume(instance);
      toast.message(m.agent_editors_heartbeat_is_back_on({}, { locale }));
    },
  };
}

export type CheckInsEditorModel = ReturnType<typeof useCheckInsEditor>;
