/** Everything the cases list route reads: the list, its filter choices, the clock and the connection. */
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";

import { useDaemonConnectionStatus } from "@/systems/status";
import { useWorkspaces } from "@/systems/workspace";

import type { CaseListSearch } from "../lib/case-search";
import { caseFilterFields } from "../lib/list-filters";
import { caseMemory } from "../lib/view-memory";
import { useCaseStream } from "./use-case-stream";
import { useCaseList } from "./use-case-list";
import { useMinuteNow } from "./use-minute-now";

export function useCasesPage(search: CaseListSearch) {
  const locale = useLocale();
  const navigate = useNavigate();
  const now = useMinuteNow();
  const online = useDaemonConnectionStatus() === "connected";
  const workspaces = useWorkspaces();
  const [changed, setChanged] = useState(false);
  useCaseStream(() => setChanged(true));
  useEffect(() => {
    caseMemory.trigger.listRead({ list: search });
  }, [search]);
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
    },
    locale
  );
  return { model, fields, now, online };
}
