import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQueryClient } from "@tanstack/react-query";
import * as m from "@compozy/i18n/messages/session_dialogs";
import * as transcript from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Button, StateGlyph } from "@compozy/ui";
import { Square } from "@compozy/ui/icons";
import { ComposerEdgeBanner } from "@/systems/session/components/composer-edge-banner";
import { useStoppedTurnChildren } from "@/systems/session/hooks/use-stopped-turn-children";
import { childSessionCountLabel } from "@/systems/session/lib/session-tree";
import type { SubagentView } from "@/systems/session/components/subagents/types";
import { use } from "react";

import { cancelSubagent } from "@/systems/session/adapters/subagent-api";
import { sessionDetailOptions } from "@/systems/session/lib/query-options";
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

function StoppedTurnChildren({
  profile,
  waiting,
}: {
  profile: string;
  waiting: readonly SubagentView[];
}) {
  const locale = useLocale();
  const children = useStoppedTurnChildren(profile, waiting);
  if (!children.count && !children.readError) return null;
  const title = children.readError
    ? transcript.transcript_couldnt_read_child_sessions({}, { locale })
    : m.session_dialogs_children_active(
        { label: childSessionCountLabel(children.count, locale) },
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
      {children.readError ? (
        <Button type="button" variant="ghost" size="sm" onClick={children.reload}>
          {m.session_dialogs_try_again({}, { locale })}
        </Button>
      ) : (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={children.loading || children.stopping}
          onClick={children.stopAll}
        >
          <Square aria-hidden="true" className="size-3 fill-current" />
          {children.stopping
            ? m.session_dialogs_stopping({}, { locale })
            : m.session_dialogs_stop_all({}, { locale })}
        </Button>
      )}
    </ComposerEdgeBanner>
  );
}
