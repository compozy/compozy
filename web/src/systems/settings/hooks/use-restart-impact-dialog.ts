import { hashKey, useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { restartItemKey } from "../lib/restart-impact-view";
import { restartImpactOptions, scheduleCoversRequest } from "../lib/restart-schedule-query";
import type { RestartImpact, ScheduledRestart, ScheduleRestartRequest } from "../types";
import {
  useAnswerScheduledRestart,
  useRestartScope,
  useScheduledRestart,
  useScheduleRestart,
} from "./use-scheduled-restart";

/** What the dialog restarts or updates: this computer, or a linked one. */
export interface RestartDialogTarget {
  request: ScheduleRestartRequest;
  /** Absent for this computer. */
  computer?: { id: string; name: string };
  /** The version that an update installs, when it is known. */
  version?: string;
}

export type RestartImpactList =
  | { status: "loading" }
  | { status: "failed"; retrying: boolean; retry: () => void }
  /** A CompozyOS version that can neither list its work nor wait. */
  | { status: "unsupported" }
  | { status: "ready"; impact: RestartImpact; added: ReadonlySet<string> };

/** The items of the first answer for one list. */
interface ImpactBaseline {
  listKey: string;
  items: ReadonlySet<string>;
}

interface RestartImpactDialogOptions {
  target: RestartDialogTarget;
  /** Starts the restart or the update at once. */
  onNow: () => Promise<unknown>;
  onDone: () => void;
  /** The restart now waits until the computer is idle. */
  onWaiting: (schedule: ScheduledRestart) => void;
}

/** Mount it when the dialog opens: the items of the first answer are the ones that are not new. */
export function useRestartImpactDialog({
  target,
  onNow,
  onDone,
  onWaiting,
}: RestartImpactDialogOptions) {
  const computerId = target.computer?.id ?? LOCAL_COMPUTER_ID;
  const scheduled = useScheduledRestart(computerId);
  const impactOptions = restartImpactOptions(
    computerId,
    useRestartScope(computerId),
    scheduled.isSupported !== false
  );
  const impact = useQuery(impactOptions);
  // The list of another profile has other items, and none of them is new.
  const listKey = hashKey(impactOptions.queryKey);
  const [baseline, setBaseline] = useState<ImpactBaseline | null>(null);
  if (impact.data && baseline?.listKey !== listKey) {
    setBaseline({ listKey, items: new Set(impact.data.items.map(restartItemKey)) });
  }

  const schedule = useScheduleRestart(computerId);
  const answer = useAnswerScheduledRestart(computerId);
  const { openSchedule } = scheduled;
  const waiting =
    openSchedule && scheduleCoversRequest(openSchedule, target.request) ? openSchedule : null;
  const now = useMutation({
    mutationFn: async (): Promise<unknown> =>
      waiting ? answer.mutateAsync({ schedule: waiting, answer: "restart_now" }) : onNow(),
    onSuccess: onDone,
  });

  return {
    list: impactList({
      isSupported: scheduled.isSupported,
      impact: impact.data,
      // A short list of a long one changes its rows without new work.
      baseline: impact.data?.truncated || !baseline ? null : baseline.items,
      isError: impact.isError,
      isFetching: impact.isFetching,
      retry: () => void impact.refetch(),
    }),
    /** The computer did not say yet if it can wait. */
    isSupportPending: scheduled.query.isPending,
    isPending: schedule.isPending || now.isPending,
    error: (now.error ?? schedule.error)?.message ?? null,
    restartNow: () => {
      schedule.reset();
      now.mutate();
    },
    restartWhenIdle: () => {
      if (waiting) {
        onWaiting(waiting);
        return;
      }
      now.reset();
      schedule.mutate(target.request, {
        onSuccess: started => (started ? onWaiting(started) : onDone()),
      });
    },
  };
}

function impactList(input: {
  isSupported: boolean | undefined;
  impact: RestartImpact | undefined;
  baseline: ReadonlySet<string> | null;
  isError: boolean;
  isFetching: boolean;
  retry: () => void;
}): RestartImpactList {
  const { impact, baseline } = input;
  if (input.isSupported === false) return { status: "unsupported" };
  if (impact) {
    const keys = impact.items.map(restartItemKey);
    const added = baseline ? keys.filter(key => !baseline.has(key)) : [];
    return { status: "ready", impact, added: new Set(added) };
  }
  if (input.isError) return { status: "failed", retrying: input.isFetching, retry: input.retry };
  return { status: "loading" };
}
