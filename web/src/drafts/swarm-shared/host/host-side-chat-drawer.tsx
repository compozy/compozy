/**
 * Pure side-chat drawer stand-in composing the real `SessionSideHeader` and
 * `SessionSidePanelBody` pure views (`_uiux.md` §S2 `with-side-chat`).
 * Sized to `w-92` (368 px) with switcher shrink enabled so the switcher, actions, and
 * hide fit cleanly inside the column without clipping.
 */
import { useState } from "react";

import type { SessionSideItem } from "@/systems/session/adapters/session-side-api";
import { SessionSideHeader } from "@/systems/session/components/side-chat/session-side-header";
import {
  SessionSidePanelBody,
  type SessionSidePanelBodyState,
} from "@/systems/session/components/side-chat/session-side-panel-body";
import {
  sideChatHeaderModelFixture,
  sideChatItemFixture,
} from "@/systems/session/mocks/side-chat-fixtures";

import {
  AgentTurn,
  TranscriptColumn,
  UserTurn,
  WorkingLine,
} from "../../always-on-agents-shared/transcript";
import { isoAgo } from "../fixtures/time";
import { alignIsoToWallClock } from "../swarm-time-format";
import { HostComposer } from "./host-session-window";

const HOST_SIDE_CHATS: readonly SessionSideItem[] = [
  sideChatItemFixture({
    id: "sess-side-backfill",
    name: "Backfill index",
    prompting: true,
    badge: "running",
    created_at: isoAgo(14),
    updated_at: isoAgo(1),
  }),
  sideChatItemFixture({
    id: "sess-side-cutover",
    name: "Cutover lock window",
    created_at: isoAgo(32),
    updated_at: isoAgo(18),
  }),
  sideChatItemFixture({
    id: "sess-side-retries",
    name: "Retry queue cap",
    state: "stopped",
    badge: "stopped",
    created_at: isoAgo(55),
    updated_at: isoAgo(40),
  }),
];

/** The host drawer's one draft: New opens it with a composer. */
const HOST_DRAFT_TAB = {
  id: "host-draft",
  title: "Draft",
  agentName: HOST_SIDE_CHATS[0]!.agent_name,
};
const HOST_DRAFT_BODY: SessionSidePanelBodyState = {
  kind: "draft",
  hero: {
    agentName: HOST_DRAFT_TAB.agentName,
    agent: undefined,
    provider: "claude",
    modelLabel: "Opus 5.5",
    quoted: false,
  },
  question: null,
  onRetry: () => undefined,
  onEdit: () => undefined,
  readOnly: false,
  composer: <HostComposer placeholder="Ask a side question…" />,
};

export interface HostSideChatDrawerProps {
  open: boolean;
  onHide: () => void;
}

export function HostSideChatDrawer({ open, onHide }: HostSideChatDrawerProps) {
  const [currentId, setCurrentId] = useState<string | null>(HOST_SIDE_CHATS[0]!.id);
  // New side chat opens a draft with its composer; empty is the state with neither.
  const [drafting, setDrafting] = useState(false);
  const [wallNowMs] = useState(() => Date.now());

  if (!open) return null;

  const alignedSides: readonly SessionSideItem[] = HOST_SIDE_CHATS.map(side => ({
    ...side,
    created_at: alignIsoToWallClock(side.created_at, wallNowMs),
    updated_at: alignIsoToWallClock(side.updated_at, wallNowMs),
  }));
  const current = alignedSides.find(side => side.id === currentId) ?? null;

  const showSide = (id: string | null) => {
    setCurrentId(id);
    setDrafting(false);
  };
  const startDraft = () => {
    setCurrentId(null);
    setDrafting(true);
  };
  const bodyState: SessionSidePanelBodyState =
    currentId === null
      ? drafting
        ? HOST_DRAFT_BODY
        : { kind: "empty", readOnly: false, onNew: startDraft }
      : {
          kind: "thread",
          thread: (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              <TranscriptColumn className="gap-4 px-4 py-4">
                <UserTurn>
                  Does{" "}
                  <code className="rounded-xs bg-code-bg px-1 py-0.5 font-mono text-small-body">
                    ledger_entries
                  </code>{" "}
                  need a backfill index before dual-read?
                </UserTurn>
                <AgentTurn>
                  Yes. Add the composite `(invoice_id, created_at)` index before flipping dual-read
                  so range scans stay under 5 ms during cutover.
                </AgentTurn>
                <WorkingLine who="Side chat" />
              </TranscriptColumn>
              <HostComposer placeholder="Ask a side question…" />
            </div>
          ),
        };

  return (
    <aside
      aria-label="Side chats"
      className="flex h-full w-92 shrink-0 flex-col overflow-hidden border-l border-line bg-canvas [&_[data-testid=side-chat-switcher]]:shrink"
      data-testid="host-side-chat-drawer"
    >
      <SessionSideHeader
        model={sideChatHeaderModelFixture({
          sides: alignedSides,
          drafts: drafting ? [HOST_DRAFT_TAB] : [],
          current: current
            ? { kind: "side", side: current }
            : drafting
              ? { kind: "draft", draft: HOST_DRAFT_TAB }
              : null,
          closed: [],
          onClose: () => showSide(null),
          onDiscardDraft: () => setDrafting(false),
          onHide,
          onNew: startDraft,
          onSelectDraft: () => startDraft(),
          onSelectSide: showSide,
        })}
      />
      <SessionSidePanelBody state={bodyState} />
    </aside>
  );
}
