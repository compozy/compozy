import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { DetailInspector, cn } from "@compozy/ui";
import type { SubagentNavigation } from "../contexts/session-subagents-context-value";
import { deriveSessionContext, type SessionContextView } from "../lib/session-context";
import { sessionSubagentCounts } from "../lib/session-subagent-summary";
import type { SessionPayload, SessionCommandsResponse, SessionUsageTurnsResponse } from "../types";
import { SessionContextMeterSection } from "./session-context-meter-section";
import { SessionContextInjectedSection } from "./session-context-injected-section";
import { SessionContextTurnsSection } from "./session-context-turns-section";
import { SessionActivitySection, type SessionActivityView } from "./session-activity-section";
import { SessionInspectorCommandsSection } from "./session-inspector-commands-section";
import { SessionInspectorOriginSection } from "./session-inspector-origin-section";
import { SessionInspectorSubagents } from "./session-inspector-subagents";
import { SessionInspectorUsageSection } from "./session-inspector-sections";
import type { InspectorUsage } from "./session-inspector-types";
import type { SubagentOpenOptions } from "./subagents/subagent-card";
import type { SubagentView } from "./subagents/types";

export type { InspectorUsage } from "./session-inspector-types";

export interface SessionInspectorProps {
  context?: SessionContextView;
  usage?: InspectorUsage | null;
  turns?: SessionUsageTurnsResponse;
  turnsUnavailable?: boolean;
  /** The first turns read is in flight. */
  turnsLoading?: boolean;
  activity?: SessionActivityView;
  /**
   * The inspected session; a started, continued or forked one gains its Origin rows, and
   * an agent advertising `compact`/`compress` gains Compact now.
   */
  session?: SessionPayload;
  /** The case this session worked on, filled by the window: the cases system owns the row. */
  caseSection?: ReactNode;
  /** The daemon command catalog; absent until the session window loads it. */
  commands?: SessionCommandsResponse;
  commandsLoading?: boolean;
  /** Opens one of the session's subagents from the Subagents roster (S10). */
  onOpenSubagent?: (subagent: SubagentView, options: SubagentOpenOptions) => void;
  /** Opens the session that started this one, from the Origin section. */
  onOpenSession?: SubagentNavigation["openSession"];
  injectedDefaultOpen?: boolean;
  turnsDefaultOpen?: boolean;
  drawerOpen?: boolean;
  onDrawerOpenChange?: (open: boolean) => void;
  className?: string;
}

export function SessionInspector({
  context = deriveSessionContext(),
  usage,
  turns,
  turnsUnavailable,
  turnsLoading,
  activity,
  session,
  caseSection,
  commands,
  commandsLoading,
  onOpenSubagent,
  onOpenSession,
  injectedDefaultOpen,
  turnsDefaultOpen,
  drawerOpen,
  onDrawerOpenChange,
  className,
}: SessionInspectorProps) {
  const locale = useLocale();

  return (
    <DetailInspector
      title={m.session_inspector_context({}, { locale })}
      className={cn("min-w-0", className)}
      drawerClassName="rounded-none border-l border-line-strong"
      onOpenChange={onDrawerOpenChange}
      open={drawerOpen}
    >
      <div className="flex flex-col gap-4.5 p-4" data-testid="session-inspector">
        <SessionContextMeterSection context={context} session={session} />
        <SessionContextInjectedSection
          injected={context.injected}
          showBars={context.used != null}
          defaultOpen={injectedDefaultOpen}
        />
        <SessionInspectorUsageSection usage={usage} loading={context.loading} />
        <SessionContextTurnsSection
          data={turns}
          unavailable={turnsUnavailable}
          loading={turnsLoading}
          defaultOpen={turnsDefaultOpen}
        />
        <SessionActivitySection activity={activity} />
        {session ? (
          <SessionInspectorCommandsSection
            catalog={commands}
            loading={commandsLoading ?? false}
            session={session}
          />
        ) : null}
        {session && sessionSubagentCounts(session) !== null ? (
          <SessionInspectorSubagents session={session} onOpen={onOpenSubagent} />
        ) : null}
        {session ? (
          <SessionInspectorOriginSection session={session} onOpenSession={onOpenSession} />
        ) : null}
        {caseSection}
      </div>
    </DetailInspector>
  );
}
