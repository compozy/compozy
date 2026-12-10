/**
 * Message list shown under the Mention Graph or Mention Matrix when an edge or node is selected.
 * Reuses `FeedMessageRow` so every message renders with CompozyOS `<Markdown>`, `#n` citations,
 * and `AgentAvatar`.
 */
import { ArrowRight, ArrowUpRight, X } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { FeedMessageRow } from "../feed-message-row";
import { goToDraft } from "../go-to-state";
import type { SwarmMessage } from "../model";

export interface SelectedPairDescriptor {
  kind: "edge" | "node";
  from: string;
  to?: string;
  count: number;
  messageSeqs?: readonly number[];
}

export interface PairMessagesSheetProps {
  selection: SelectedPairDescriptor;
  messages: readonly SwarmMessage[];
  onClose: () => void;
}

function displayParticipant(name: string): string {
  return name === "operator" ? "You" : name;
}

function avatarSeed(name: string): string {
  return name === "operator" ? "operator-you" : name;
}

export function PairMessagesSheet({ selection, messages, onClose }: PairMessagesSheetProps) {
  const fromLabel = displayParticipant(selection.from);
  const toLabel = selection.to ? displayParticipant(selection.to) : null;
  const countText = selection.count === 1 ? "1 mention" : `${selection.count} mentions`;

  return (
    <section
      aria-label={
        toLabel
          ? `Messages where ${fromLabel} mentioned ${toLabel}`
          : `Messages involving ${fromLabel}`
      }
      className="flex min-h-0 flex-1 max-h-[54%] flex-col border-t border-line bg-canvas"
      data-slot="pair-messages-sheet"
      data-testid="pair-messages-sheet"
    >
      <div className="flex h-9 shrink-0 items-center gap-2 border-b border-line-soft bg-canvas-soft px-3">
        <div className="flex min-w-0 flex-1 items-center gap-1.5 text-micro">
          <AgentAvatar
            appearance={{ avatar: "generated", seed: avatarSeed(selection.from) }}
            label={fromLabel}
            quietIdle
            size={18}
            still
          />
          <span className="max-w-28 truncate font-medium text-fg-strong" title={fromLabel}>
            {fromLabel}
          </span>
          {toLabel && selection.to ? (
            <>
              <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-subtle" />
              <AgentAvatar
                appearance={{ avatar: "generated", seed: avatarSeed(selection.to) }}
                label={toLabel}
                quietIdle
                size={18}
                still
              />
              <span className="max-w-28 truncate font-medium text-fg-strong" title={toLabel}>
                {toLabel}
              </span>
            </>
          ) : null}
          <span aria-hidden="true" className="text-subtle">
            ·
          </span>
          <span className="shrink-0 text-muted-foreground tabular-nums">{countText}</span>
        </div>

        <Button
          className="shrink-0"
          data-testid="pair-open-in-messages"
          onClick={() => goToDraft("swarm-07-messages", "filter-member")}
          size="xs"
          type="button"
          variant="quiet"
        >
          Messages
          <ArrowUpRight aria-hidden="true" className="size-3" />
        </Button>

        <Button
          aria-label="Close message list"
          data-testid="pair-messages-close"
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto px-3 py-1.5">
        {messages.length > 0 ? (
          messages.map((msg, idx) => (
            <FeedMessageRow
              key={msg.id}
              message={msg}
              onJumpToSeq={() => goToDraft("swarm-07-messages", "citation-jump")}
              onSelectMember={() => goToDraft("swarm-07-messages", "filter-member")}
              separated={idx > 0}
            />
          ))
        ) : (
          <p className="m-0 py-3 text-small-body text-muted-foreground">
            {selection.messageSeqs && selection.messageSeqs.length > 0 ? (
              <>
                Referenced in messages{" "}
                {selection.messageSeqs.map((seq, idx) => (
                  <span key={seq}>
                    {idx > 0 ? ", " : ""}
                    <span className="font-mono text-mono-id text-fg">#{seq}</span>
                  </span>
                ))}
                .
              </>
            ) : (
              "No messages recorded in the current replay window."
            )}
          </p>
        )}
      </div>
    </section>
  );
}
