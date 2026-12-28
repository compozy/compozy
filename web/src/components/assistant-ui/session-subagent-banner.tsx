import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import * as m from "@compozy/i18n/messages/session_dialogs";
import * as transcript from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Button, StateGlyph, toast } from "@compozy/ui";
import { Square } from "@compozy/ui/icons";
import { ComposerEdgeBanner } from "@/systems/session/components/composer-edge-banner";
import { stopSession } from "@/systems/session/adapters/session-lifecycle-api";
import { sessionSidesOptions } from "@/systems/session/lib/session-side-query-options";
import { invalidateSessionMutationQueries } from "@/systems/session/lib/session-query-invalidation";
import { childSessionCountLabel, isLiveChild } from "@/systems/session/lib/session-tree";
import type { SubagentView } from "@/systems/session/components/subagents/types";
import { use } from "react";

import { cancelSubagent } from "@/systems/session/adapters/subagent-api";
import {
  sessionDetailOptions,
  sessionDescendantsOptions,
} from "@/systems/session/lib/query-options";
import { SubagentWaitingBanner } from "@/systems/session/components/subagents/subagent-waiting-banner";
import {
  subagentWaitingBannerRows,
  subagentWakePending,
} from "@/systems/session/components/subagents/subagent-format";
import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import {
  useSessionSubagentRoster,
  useSubagentRosterContext,
} from "@/systems/session/hooks/use-subagent-roster-context";

/**
 * The composer's waiting banner (S5, UT-W13): while the parent has no running
 * turn and delegated subagents still work, it names them and offers one Stop
 * that cancels every one of them through the cancel route. The glyph breathes
 * while a settled result waits to wake the parent.
 */
export function SessionSubagentBanner({
  parentTurnRunning,
  stoppedTurnProfile,
}: {
  parentTurnRunning: boolean;
  stoppedTurnProfile?: string;
}) {
  const computerId = useCurrentComputerId();
  const queryClient = useQueryClient();
  const { workspaceId, sessionId, onOpen } = useSubagentRosterContext();
  const roster = useSessionSubagentRoster();
  const navigation = use(SubagentNavigationContext);
  const waiting = subagentWaitingBannerRows(roster.rows, parentTurnRunning);
  if (!parentTurnRunning && stoppedTurnProfile && sessionId) {
    return <StoppedTurnChildren profile={stoppedTurnProfile} waiting={waiting} />;
  }
  if (waiting.length === 0) return null;
  return (
    <SubagentWaitingBanner
      subagents={waiting}
      wakePending={subagentWakePending(roster.rows)}
      onOpen={onOpen ? subagent => onOpen(subagent, { newWindow: false }) : undefined}
      onShowAll={navigation?.showSubagents}
      onStop={async () => {
        const parent = await queryClient.fetchQuery({
          ...sessionDetailOptions(workspaceId, sessionId, computerId),
          staleTime: 0,
        });
        return Promise.all(
          waiting.map(subagent =>
            isRemoteComputerId(computerId)
              ? cancelSubagent(workspaceId, subagent.id, parent.profile_name, "", computerId)
              : cancelSubagent(workspaceId, subagent.id, parent.profile_name)
          )
        );
      }}
    />
  );
}

/** Side chats have their own catalog. A delegation and its session share one stop target. */
function StoppedTurnChildren({
  profile,
  waiting,
}: {
  profile: string;
  waiting: readonly SubagentView[];
}) {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const client = useQueryClient();
  const { workspaceId, sessionId } = useSubagentRosterContext();
  const tree = useQuery({
    ...sessionDescendantsOptions(
      { workspace_id: workspaceId, id: sessionId, profile_name: profile },
      computerId
    ),
    retry: false,
    refetchInterval: query => (query.state.data?.some(isLiveChild) ? 5000 : false),
  });
  const sides = useQuery({
    ...sessionSidesOptions(workspaceId, sessionId, { computerId }),
    staleTime: 0,
    retry: false,
  });
  const targets = new Map<string, string | null>();
  for (const child of tree.data ?? []) if (isLiveChild(child)) targets.set(child.id, null);
  for (const side of sides.data ?? [])
    if (!side.archived_at && side.state !== "stopped") targets.set(side.id, null);
  for (const row of waiting) targets.set(row.child_session_id || row.id, row.id);
  const failed = m.session_dialogs_stop_children_failed({}, { locale });
  const stop = useMutation({
    mutationFn: async () => {
      const results = await Promise.allSettled(
        [...targets].map(async ([id, subagent]) => {
          if (subagent) {
            await cancelSubagent(workspaceId, subagent, profile, "", computerId);
            return;
          }
          const result = await stopSession(
            workspaceId,
            id,
            profile,
            { wait: true, includeChildren: true },
            computerId
          );
          if (!result.verified || result.state !== "stopped") throw new Error(failed);
        })
      );
      if (results.some(result => result.status === "rejected")) throw new Error(failed);
    },
    onError: () => toast.error(failed),
    onSettled: async () => {
      await Promise.all([
        tree.refetch(),
        sides.refetch(),
        invalidateSessionMutationQueries(client, workspaceId, sessionId, computerId),
      ]);
    },
  });
  const readError = tree.isError || sides.isError;
  if (!targets.size && !readError) return null;
  const title = readError
    ? transcript.transcript_couldnt_read_child_sessions({}, { locale })
    : m.session_dialogs_children_active(
        { label: childSessionCountLabel(targets.size, locale) },
        { locale }
      );
  return (
    <ComposerEdgeBanner
      aria-label={title}
      data-slot="stopped-turn-children"
      className="flex min-h-10 items-center gap-2.5 py-1.75 pr-2 pl-3"
    >
      <StateGlyph state="delegated" />
      <span
        role="status"
        className="min-w-0 flex-1 truncate text-transcript-meta font-medium text-fg-strong"
      >
        {title}
      </span>
      {readError ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => {
            void tree.refetch();
            void sides.refetch();
          }}
        >
          {m.session_dialogs_try_again({}, { locale })}
        </Button>
      ) : (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={tree.isPending || sides.isPending || stop.isPending}
          onClick={() => stop.mutate()}
        >
          <Square aria-hidden="true" className="size-3 fill-current" />
          {stop.isPending
            ? m.session_dialogs_stopping({}, { locale })
            : m.session_dialogs_stop_all({}, { locale })}
        </Button>
      )}
    </ComposerEdgeBanner>
  );
}
