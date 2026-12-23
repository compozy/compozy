/** The Sessions window the search opens over, and the one it lands in. */
import { MessageSquare } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { StateGlyph, type TopbarSlotValue } from "@compozy/ui";

import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import { SessionPanelToggle } from "@/systems/session/components/session-panel-toggle";
import { SessionPrimaryAction } from "@/systems/session/components/session-primary-action";
import { SessionListModelCatalogContext } from "@/systems/session/hooks/use-session-list-filter-sources";
import { agentCatalog } from "@/systems/session/mocks/session-list-declutter-fixtures";
import type { SessionPayload } from "@/systems/session/types";
import { WorkspaceBadge } from "@/systems/workspace/components/workspace-badge";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import {
  projectName,
  RUNTIME_MODELS,
  RUNTIME_PROVIDERS,
} from "../session-list-filter-kit/fixtures";

const noop = () => undefined;
const MODEL_CATALOG = { providers: RUNTIME_PROVIDERS, models: RUNTIME_MODELS };
const IDENTITIES = agentCatalog();
const readIdentities = () => IDENTITIES;

/** The same rule as the Sessions window: below 880 px the list and the session do not share it. */
const NARROW = "(max-width: 879.98px)";

function actionsOf(session: SessionPayload, narrow: boolean): TopbarSlotValue {
  const archived = session.archived_at !== null;
  return {
    glyph: archived ? <StateGlyph size="sm" state="idle" /> : undefined,
    glyphPresentation: archived ? "state" : undefined,
    actions: (
      <>
        {archived ? (
          <SessionPrimaryAction
            controlsBusy={false}
            isStopping={false}
            isUnarchiving={false}
            onStop={noop}
            onUnarchive={noop}
            showStopAction={false}
            showUnarchiveAction
          />
        ) : null}
        <SessionPanelToggle onToggle={noop} open={!narrow} panel="sidebar" />
        {narrow ? null : <SessionPanelToggle onToggle={noop} open={false} panel="inspector" />}
      </>
    ),
  };
}

export function SearchDesk({
  session,
  rail,
  children,
  overlay,
  scope = "All projects",
  narrowShows = "conversation",
}: {
  session: SessionPayload;
  rail: ReactNode;
  children: ReactNode;
  overlay?: ReactNode;
  scope?: string;
  /** What a narrow window shows. */
  narrowShows?: "conversation" | "list";
}) {
  const narrow = useMediaQuery(NARROW);
  return (
    <AgentIdentityCatalogContext value={readIdentities}>
      <SessionListModelCatalogContext value={() => MODEL_CATALOG}>
        <DraftShell
          app="sessions"
          glyph={<MessageSquare />}
          leading={
            <WorkspaceBadge
              identity={{ kind: "project", name: projectName(session.workspace_id) }}
              variant="chrome"
            />
          }
          overlay={overlay}
          scope={scope}
          sessionBadge={1}
          title={session.name}
          topbar={actionsOf(session, narrow)}
        >
          <div className="flex min-h-0 min-w-0 flex-1">
            {narrow && narrowShows === "conversation" ? null : rail}
            {narrow && narrowShows === "list" ? null : (
              <div className="flex min-w-0 flex-1 flex-col border-l border-line">{children}</div>
            )}
          </div>
        </DraftShell>
      </SessionListModelCatalogContext>
    </AgentIdentityCatalogContext>
  );
}
