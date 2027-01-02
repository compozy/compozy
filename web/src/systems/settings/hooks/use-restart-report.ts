import { hashKey, useQuery } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { restartHistoryOptions, restartReportOptions } from "../lib/restart-report-query";
import { useRestartScope } from "./use-scheduled-restart";

/** The restarts of this computer, and the report of the newest one. */
export function useRestartReport() {
  const scope = useRestartScope(LOCAL_COMPUTER_ID);
  const historyOptions = restartHistoryOptions(LOCAL_COMPUTER_ID, scope);
  const history = useQuery(historyOptions);
  const [newest, ...earlier] = history.data ?? [];
  const report = useQuery(restartReportOptions(LOCAL_COMPUTER_ID, scope, newest?.id ?? ""));
  const failed = history.data === undefined ? history : report;
  const data = history.data && !newest ? null : report.data;
  const isError = failed.isError && failed.data === undefined;
  return {
    /** The profiles that the report covers. The same restart has one report for each scope. */
    scopeKey: hashKey(historyOptions.queryKey),
    /** Undefined while it loads, and null when CompozyOS never restarted. */
    report: data,
    earlier,
    isError,
    /** True when nothing loads, so the newest restart is the one on the page. */
    isCurrent: !history.isFetching && (data !== undefined || isError),
    isRetrying: failed.isFetching,
    retry: () => void failed.refetch(),
    refresh: history.refetch,
  };
}

/** One earlier restart, read when its row opens. */
export function useEarlierRestart(id: string) {
  const scope = useRestartScope(LOCAL_COMPUTER_ID);
  return useQuery(restartReportOptions(LOCAL_COMPUTER_ID, scope, id));
}
