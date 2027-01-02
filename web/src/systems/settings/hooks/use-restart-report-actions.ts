import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { profilesListOptions } from "@/systems/profiles";
import { continueInterruptedSession, invalidateSessionMutationQueries } from "@/systems/session";
import {
  runTerminalAgain,
  TerminalApiError,
  terminalRunAgainRefusal,
} from "@/systems/terminal/parts";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { continueDaemonRestart } from "../adapters/restart-report-api";
import { settingsKeys } from "../lib/query-keys";
import {
  restartReportItemKey,
  type RestartActedItem,
  type RestartActedItems,
  type RestartItemProgress,
} from "../lib/restart-report-view";
import type { RestartReportItem } from "../types";

const STARTED_ELSEWHERE: ReadonlySet<string> = new Set([
  "terminal_run_changed",
  "terminal_running",
]);
const NO_ACTED_ITEMS: RestartActedItems = new Map();

type ProfileNameOf = (item: RestartReportItem) => string | undefined;
/** Null when the item settled somewhere else, so the report alone describes it. */
type ActionResult = readonly [RestartReportItem, RestartItemProgress | null];

interface ActionInput {
  items: readonly RestartReportItem[];
  run: (profileOf: ProfileNameOf) => Promise<ActionResult[]>;
}

/** Continues the work of the report, or runs a command again, and remembers each result. */
export function useRestartReportActions() {
  const queryClient = useQueryClient();
  const [acted, setActed] = useState<RestartActedItems>(NO_ACTED_ITEMS);

  const record = (results: readonly ActionResult[]) =>
    setActed(current => {
      const next = new Map<string, RestartActedItem>(current);
      for (const [item, progress] of results) {
        const key = restartReportItemKey(item);
        if (progress) next.set(key, { item, progress });
        else next.delete(key);
      }
      return next;
    });

  const { mutate } = useMutation({
    mutationFn: async ({ run }: ActionInput) => {
      // A request takes one profile by its name, and an item has only the ID.
      const profiles = await queryClient.ensureQueryData(profilesListOptions());
      const names = new Map(profiles.map(({ id, name }) => [id, name]));
      const results = await run(item => names.get(item.profile_id));
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: settingsKeys.forComputer(LOCAL_COMPUTER_ID).restartReportsRoot(),
        }),
        ...results.flatMap(([item]) =>
          item.session_id && item.kind === "turn"
            ? [
                invalidateSessionMutationQueries(
                  queryClient,
                  workspaceSelectorOf(item),
                  item.session_id,
                  LOCAL_COMPUTER_ID
                ),
              ]
            : []
        ),
      ]);
      return results;
    },
    onMutate: ({ items }) => record(items.map(item => [item, { status: "starting" }])),
    onSuccess: record,
    onError: (_error, { items }) => record(items.map(item => [item, { status: "no_reply" }])),
  });

  return {
    acted,
    continueItem: (item: RestartReportItem) =>
      mutate({
        items: [item],
        run: async profileOf => [[item, await continueOne(item, profileOf(item))]],
      }),
    continueAll: (restartId: string, items: readonly RestartReportItem[]) =>
      mutate({ items, run: profileOf => continueEach(restartId, items, profileOf) }),
    runAgain: (item: RestartReportItem) =>
      mutate({
        items: [item],
        run: async profileOf => [[item, await runAgain(item, profileOf(item))]],
      }),
  };
}

/** An item of User scope has no workspace. Its routes and its cache use the selector. */
function workspaceSelectorOf(item: RestartReportItem): string {
  return item.workspace_id || USER_SCOPE_SELECTOR;
}

async function continueOne(
  item: RestartReportItem,
  profile: string | undefined
): Promise<RestartItemProgress | null> {
  if (!item.session_id || !item.interruption_id || profile === undefined)
    return { status: "no_reply" };
  const result = await continueInterruptedSession(
    item.session_id,
    item.interruption_id,
    profile,
    LOCAL_COMPUTER_ID
  );
  if (result.status === "settled") return null;
  return result.status === "continuing" ? { status: "accepted" } : result;
}

/** One request for each profile. A profile without a reply does not change the others. */
async function continueEach(
  restartId: string,
  items: readonly RestartReportItem[],
  profileOf: ProfileNameOf
): Promise<ActionResult[]> {
  const byProfile = new Map<string | undefined, RestartReportItem[]>();
  for (const item of items) {
    const profile = profileOf(item);
    const owned = byProfile.get(profile);
    if (owned) owned.push(item);
    else byProfile.set(profile, [item]);
  }
  const answers = await Promise.all(
    Array.from(byProfile, async ([profile, owned]): Promise<ActionResult[]> => {
      if (profile === undefined) return owned.map(item => [item, { status: "no_reply" }]);
      try {
        const results = await continueDaemonRestart(LOCAL_COMPUTER_ID, restartId, profile);
        const byInterruption = new Map(results.map(result => [result.interruption_id, result]));
        return owned.map(item => {
          const result = byInterruption.get(item.interruption_id ?? "");
          if (result?.status === "continuing") return [item, { status: "accepted" }];
          if (result?.status === "refused")
            return [item, { status: "refused", reason: result.reason }];
          return [item, null];
        });
      } catch {
        return owned.map(item => [item, { status: "no_reply" }]);
      }
    })
  );
  return answers.flat();
}

async function runAgain(
  item: RestartReportItem,
  profile: string | undefined
): Promise<RestartItemProgress | null> {
  if (item.run === undefined || profile === undefined) return { status: "no_reply" };
  try {
    await runTerminalAgain(workspaceSelectorOf(item), item.id, item.run, { profile });
    return { status: "accepted" };
  } catch (error) {
    // Another client started it first, so the command runs.
    if (error instanceof TerminalApiError && STARTED_ELSEWHERE.has(error.code))
      return { status: "accepted" };
    const refusal = terminalRunAgainRefusal(
      error instanceof Error ? error : new Error(String(error))
    );
    // CompozyOS starts it now, so the next report says how that goes on.
    if (refusal.kind === "unavailable" && refusal.reason === "relaunch_active") return null;
    return { status: "not_run", refusal };
  }
}
