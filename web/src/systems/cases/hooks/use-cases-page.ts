/** Everything the cases list route reads: the list, its filter choices, the clock and the connection. */
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { useProfileReadScope } from "@/systems/profiles";
import { useDaemonConnectionStatus } from "@/systems/status";
import { useWorkspaces } from "@/systems/workspace";

import type { CaseListSearch } from "../lib/case-search";
import { caseFilterFields } from "../lib/list-filters";
import { quietReadOptions } from "../lib/query-options";
import { DEFAULT_QUIET_PERIOD, quietSince } from "../lib/quiet-search";
import { caseMemory } from "../lib/view-memory";
import type { QuietAgent } from "../types";
import { useCaseStream } from "./use-case-stream";
import { useCaseList } from "./use-case-list";
import { useMinuteNow } from "./use-minute-now";

/** The always-on agents that open no new case now. Only the present is stored. */
function usePausedAgents(): QuietAgent[] {
  const { params } = useProfileReadScope();
  const [since] = useState(() => quietSince(DEFAULT_QUIET_PERIOD, Date.now()));
  const quiet = useQuery(quietReadOptions({ ...params, since }));
  return (quiet.data?.agents ?? []).filter(agent => agent.state === "paused");
}

export function useCasesPage(search: CaseListSearch) {
  const locale = useLocale();
  const navigate = useNavigate();
  const now = useMinuteNow();
  const { aggregate } = useProfileReadScope();
  const windowId = useWorktreeScopeId();
  const online = useDaemonConnectionStatus() === "connected";
  const workspaces = useWorkspaces();
  const [changed, setChanged] = useState(false);
  useCaseStream(() => setChanged(true));
  useEffect(() => {
    caseMemory.trigger.listRead({ window: windowId, list: search });
  }, [windowId, search]);
  const model = useCaseList(
    search,
    next => void navigate({ to: "/cases", search: next, replace: true }),
    changed
  );
  const fields = caseFilterFields(
    search,
    {
      projects: (workspaces.data ?? []).map(({ id, name }) => ({ id, name })),
      rows: model.rows,
      aggregate,
    },
    locale
  );
  const pausedAgents = usePausedAgents();
  return { model, fields, now, online, pausedAgents };
}
