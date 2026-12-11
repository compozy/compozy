/**
 * Pure side-chat drawer stand-in composing the real `SessionSideHeader` and
 * `SessionSidePanelBody` pure views (`_uiux.md` §S2 `with-side-chat`).
 * Sized to `w-92` (368 px) with switcher shrink enabled so switcher, main status,
 * close, and hide fit cleanly inside the column without clipping.
 */
import { useState } from "react";

import type { SessionSideItem } from "@/systems/session/adapters/session-side-api";
import { SessionSideHeader } from "@/systems/session/components/side-chat/session-side-header";
import {
  SessionSidePanelBody,
  type SessionSidePanelBodyState,
} from "@/systems/session/components/side-chat/session-side-panel-body";
import { sideMainStatus } from "@/systems/session/lib/session-side";
import { sideChatMainSessionFixture } from "@/systems/session/mocks/side-chat-fixtures";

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
  {
    id: "sess-side-backfill",
    name: "Backfill index",
    state: "active",
    prompting: true,
    pending_permission_count: 0,
    pending_clarify_count: 0,
    archived_at: null,
    created_at: isoAgo(14),
    updated_at: isoAgo(1),
  },
  {
    id: "sess-side-cutover",
    name: "Cutover lock window",
    state: "active",
    prompting: false,
    pending_permission_count: 0,
    pending_clarify_count: 0,
    archived_at: null,
    created_at: isoAgo(32),
    updated_at: isoAgo(18),
  },
  {
    id: "sess-side-retries",
    name: "Retry queue cap",
    state: "stopped",
    prompting: false,
    pending_permission_count: 0,
    pending_clarify_count: 0,
    archived_at: null,
    created_at: isoAgo(55),
    updated_at: isoAgo(40),
  },
];

export interface HostSideChatDrawerProps {
  open: boolean;
  onHide: () => void;
}

export function HostSideChatDrawer({ open, onHide }: HostSideChatDrawerProps) {
  const [currentId, setCurrentId] = useState<string | null>(HOST_SIDE_CHATS[0]!.id);
  const [draft, setDraft] = useState("");
  const [wallNowMs] = useState(() => Date.now());

  if (!open) return null;

  const alignedSides: readonly SessionSideItem[] = HOST_SIDE_CHATS.map(side => ({
    ...side,
    created_at: alignIsoToWallClock(side.created_at, wallNowMs),
    updated_at: alignIsoToWallClock(side.updated_at, wallNowMs),
  }));
  const mainStatus = sideMainStatus(sideChatMainSessionFixture, true);

  const bodyState: SessionSidePanelBodyState =
    currentId === null
      ? {
          kind: "new",
          draft,
          onDraftChange: setDraft,
          onSend: () => {
            setDraft("");
            setCurrentId(HOST_SIDE_CHATS[0]!.id);
          },
        }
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
        currentId={currentId}
        mainStatus={mainStatus}
        onClose={currentId ? () => setCurrentId(null) : undefined}
        onHide={onHide}
        onNew={() => setCurrentId(null)}
        onSelect={setCurrentId}
        sides={alignedSides}
      />
      <SessionSidePanelBody state={bodyState} />
    </aside>
  );
}
