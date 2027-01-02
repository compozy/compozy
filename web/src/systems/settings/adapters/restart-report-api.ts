import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";

import { apiClientFor, type ComputerId } from "@/lib/api-client";

import type {
  RestartContinueResult,
  RestartReport,
  RestartReportItem,
  RestartScope,
  RestartSummary,
} from "../types";
import { unwrapSettingsResponse } from "./settings-api-error";

/** The daemon keeps this many restarts, and one page holds as many items. */
const PAGE_LIMIT = 50;

export async function listDaemonRestarts(
  computerId: ComputerId,
  scope: RestartScope,
  signal?: AbortSignal
): Promise<RestartSummary[]> {
  const body = unwrapSettingsResponse(
    await apiClientFor(computerId).GET("/api/daemon/restarts", {
      params: { query: { ...scope, limit: PAGE_LIMIT } },
      signal,
    }),
    m.restart_report_load_failed({}, { locale: getLocale() })
  );
  return body.restarts;
}

/** One report with all its items. The counts are those of the first page. */
export async function getDaemonRestart(
  computerId: ComputerId,
  id: string,
  scope: RestartScope,
  signal?: AbortSignal
): Promise<RestartReport> {
  const readPage = async (cursor?: string) =>
    unwrapSettingsResponse(
      await apiClientFor(computerId).GET("/api/daemon/restarts/{id}", {
        params: {
          path: { id },
          query: { ...scope, limit: PAGE_LIMIT, ...(cursor ? { cursor } : {}) },
        },
        signal,
      }),
      m.restart_report_item_load_failed({}, { locale: getLocale() })
    );
  const first = await readPage();
  const items: RestartReportItem[] = [...first.items];
  const read = new Set<string>();
  let cursor = first.next_cursor;
  while (cursor && !read.has(cursor)) {
    read.add(cursor);
    const page = await readPage(cursor);
    items.push(...page.items);
    cursor = page.next_cursor;
  }
  return { ...first, items, next_cursor: undefined };
}

/** Continues each open turn of one profile. The daemon accepts one profile for each request. */
export async function continueDaemonRestart(
  computerId: ComputerId,
  id: string,
  profile: string
): Promise<RestartContinueResult[]> {
  const body = unwrapSettingsResponse(
    await apiClientFor(computerId).POST("/api/daemon/restarts/{id}/continue", {
      params: { path: { id }, query: { profile } },
    }),
    m.restart_report_continue_request_failed({}, { locale: getLocale() })
  );
  return body.results;
}
