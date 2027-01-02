import type { SessionReportData } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useAuiState } from "@assistant-ui/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  agentInstanceAwayOptions,
  agentInstanceIndeterminateReportsOptions,
  agentInstancePausedUnattended,
} from "@/systems/agent";

import { deriveAwayDigest } from "../lib/session-away";
import { reportAgent } from "../lib/session-report-identity";
import { threadPrompts } from "../lib/session-report-picks";
import { useProjectedReport } from "./use-projected-report";

const NO_INSTANCE = { id: "", profile_name: "" };

export function useSessionReportPart(published: SessionReportData) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const { data, instance, instances } = useProjectedReport(published);
  const agent = reportAgent(instance, m.session_actions_your_agent({}, { locale }));
  const { data: away } = useQuery({
    ...agentInstanceAwayOptions(instance ?? NO_INSTANCE, computerId),
    enabled: Boolean(instance),
  });
  const [now] = useState(() => Date.now());
  const prompts = useAuiState(state => threadPrompts(state.thread.messages));
  const digest = away
    ? deriveAwayDigest(
        away,
        agent.label,
        now,
        prompts,
        {
          held: instance?.held_wakes ?? 0,
          pausedNow: agentInstancePausedUnattended(instance),
        },
        locale
      )
    : null;
  const resumable = agentInstancePausedUnattended(instance) ? instance : undefined;
  const leads = digest?.firstReportId === data.report_id;
  const { data: indeterminate } = useQuery({
    ...agentInstanceIndeterminateReportsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: Boolean(instance),
  });
  const unsure = indeterminate?.some(report => report.id === data.report_id) ?? false;
  return { data, instance, instances, computerId, agent, digest, resumable, leads, unsure };
}
