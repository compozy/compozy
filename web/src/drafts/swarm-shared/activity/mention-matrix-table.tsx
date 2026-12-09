/**
 * Accessible matrix table alternative for S10 Mention Graph (US-023 AC-4).
 * Ported from AffectUI `conflict-radar-clean.tsx` onto semantic HTML `<table>` and Compozy tokens.
 * Fits 440 px cleanly up to 10 members with avatar-only column heads (full name on hover/focus),
 * empty zero-mention cells, and horizontal scroll with a sticky first column above 10 members.
 */
import { Network } from "@compozy/ui/icons";

import { Empty, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmMentionEdge, SwarmMessage } from "../model";
import { buildMentionMatrix, selectEdgeMessages } from "./matrix-model";
import { PairMessagesSheet, type SelectedPairDescriptor } from "./pair-messages-sheet";

const STICKY_SCROLL_THRESHOLD = 8;

export interface MentionMatrixTableProps {
  mentionEdges: readonly SwarmMentionEdge[];
  messages: readonly SwarmMessage[];
  playheadMs: number;
  selectedEdgeId: string | null;
  onSelectEdgeId: (id: string | null) => void;
}

function participantLabel(name: string): string {
  return name === "operator" ? "You" : name;
}

function participantSeed(name: string): string {
  return name === "operator" ? "operator-you" : name;
}

export function MentionMatrixTable({
  mentionEdges,
  messages,
  playheadMs,
  selectedEdgeId,
  onSelectEdgeId,
}: MentionMatrixTableProps) {
  const matrix = buildMentionMatrix(mentionEdges, messages, playheadMs);

  if (matrix.participants.length === 0) {
    return (
      <div
        className="flex min-h-0 flex-1 items-center justify-center p-6"
        data-testid="activity-matrix-empty"
      >
        <Empty
          description="Mentions appear here as members reference each other in Messages."
          icon={Network}
          size="compact"
          title="Nobody has mentioned anyone yet."
        />
      </div>
    );
  }

  const scrollsHorizontally = matrix.participants.length > STICKY_SCROLL_THRESHOLD;
  const firstColWidthClass = scrollsHorizontally ? "w-[104px] min-w-[104px]" : "w-[92px]";

  const selectedEdge = selectedEdgeId
    ? mentionEdges.find(edge => edge.id === selectedEdgeId)
    : undefined;

  const selection: SelectedPairDescriptor | null = selectedEdge
    ? {
        kind: "edge",
        from: selectedEdge.from,
        to: selectedEdge.to,
        count: selectedEdge.weight,
        messageSeqs: selectedEdge.messageSeqs,
      }
    : null;

  const pairMessages = selectedEdge ? selectEdgeMessages(messages, selectedEdge) : [];

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-slot="swarm-mention-matrix"
      data-testid="activity-mention-matrix"
    >
      <div
        className={cn(
          "min-h-0 flex-1 overflow-y-auto",
          scrollsHorizontally ? "overflow-x-auto" : "overflow-x-hidden"
        )}
      >
        <table
          className={cn(
            "border-collapse text-left text-micro",
            scrollsHorizontally ? "w-max min-w-full" : "w-full table-fixed"
          )}
        >
          <caption className="sr-only">
            Matrix of who mentioned whom in the swarm. Rows mention columns; select a non-zero count
            to read messages between that pair.
          </caption>
          <thead className="sticky top-0 z-10 bg-canvas">
            <tr className="h-12 border-b border-line">
              <th
                className={cn(
                  "sticky left-0 z-20 border-r border-line-soft bg-canvas px-2 font-medium text-muted-foreground",
                  firstColWidthClass
                )}
                scope="col"
              >
                <span className="whitespace-nowrap">From ↓ To →</span>
              </th>
              {matrix.participants.map(target => {
                const label = participantLabel(target);
                return (
                  <th
                    className={cn(
                      "px-0.5 text-center font-normal text-muted-foreground",
                      scrollsHorizontally && "w-12 min-w-12"
                    )}
                    key={target}
                    scope="col"
                  >
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <span
                            aria-label={label}
                            className="flex w-full min-w-0 flex-col items-center justify-center gap-0.5 rounded-xs px-0.5 py-1 outline-none focus-visible:shadow-focus-ring"
                            tabIndex={0}
                          />
                        }
                      >
                        <AgentAvatar
                          appearance={{ avatar: "generated", seed: participantSeed(target) }}
                          label={label}
                          quietIdle
                          size={18}
                          still
                        />
                        <span className="w-full truncate text-center text-micro leading-none font-medium text-muted-foreground">
                          {label}
                        </span>
                      </TooltipTrigger>
                      <TooltipContent side="top">{label}</TooltipContent>
                    </Tooltip>
                  </th>
                );
              })}
              <th
                className={cn(
                  "border-l border-line-soft px-1.5 text-right font-medium text-muted-foreground",
                  scrollsHorizontally ? "w-11 min-w-11" : "w-[42px]"
                )}
                scope="col"
              >
                Sent
              </th>
            </tr>
          </thead>
          <tbody>
            {matrix.rows.map(row => {
              const fromLabel = participantLabel(row.from);
              return (
                <tr className="h-9 transition-colors hover:bg-surface-2/40" key={row.from}>
                  <th
                    className={cn(
                      "sticky left-0 z-10 border-r border-line-soft bg-canvas px-2 font-medium text-fg-strong",
                      firstColWidthClass
                    )}
                    scope="row"
                  >
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <span
                            className="flex min-w-0 items-center gap-1.5 rounded-xxs outline-none focus-visible:shadow-focus-ring"
                            tabIndex={0}
                          />
                        }
                      >
                        <AgentAvatar
                          appearance={{ avatar: "generated", seed: participantSeed(row.from) }}
                          label={fromLabel}
                          quietIdle
                          size={18}
                          still
                        />
                        <span className="min-w-0 truncate text-small-body font-medium text-fg-strong">
                          {fromLabel}
                        </span>
                      </TooltipTrigger>
                      <TooltipContent side="right">{fromLabel}</TooltipContent>
                    </Tooltip>
                  </th>

                  {row.cells.map(cell => {
                    const isSelf = cell.from === cell.to;
                    const isSelected = Boolean(cell.edgeId && cell.edgeId === selectedEdgeId);
                    const toLabel = participantLabel(cell.to);
                    const intensityPct =
                      matrix.maxWeight > 0
                        ? Math.max(24, Math.round((cell.weight / matrix.maxWeight) * 100))
                        : 0;

                    return (
                      <td
                        className={cn(
                          "p-0.5 text-center align-middle",
                          isSelf && "bg-sunken/35"
                        )}
                        key={`${cell.from}-${cell.to}`}
                      >
                        {isSelf ? (
                          <span className="sr-only">Self</span>
                        ) : cell.weight > 0 && cell.edgeId ? (
                          <button
                            aria-label={`${fromLabel} mentioned ${toLabel} ${cell.weight} ${cell.weight === 1 ? "time" : "times"}`}
                            aria-pressed={isSelected}
                            className={cn(
                              "relative mx-auto flex h-7 w-7 flex-col items-center justify-center gap-0.5 rounded-xs border outline-none transition-colors focus-visible:shadow-focus-ring",
                              isSelected
                                ? "border-line-strong bg-selected text-fg-strong"
                                : "border-line bg-canvas-soft text-fg hover:border-line-strong hover:bg-surface-2"
                            )}
                            data-testid={`matrix-cell-${cell.from}-${cell.to}`}
                            onClick={() => onSelectEdgeId(isSelected ? null : cell.edgeId)}
                            type="button"
                          >
                            <span className="text-micro leading-none font-medium tabular-nums">
                              {cell.weight}
                            </span>
                            <span
                              aria-hidden="true"
                              className="h-0.5 w-4.5 overflow-hidden rounded-pill bg-surface-2"
                            >
                              <span
                                className="block h-full rounded-pill bg-fg-2"
                                style={{ width: `${intensityPct}%` }}
                              />
                            </span>
                          </button>
                        ) : (
                          <span className="sr-only">0 mentions</span>
                        )}
                      </td>
                    );
                  })}

                  <td className="border-l border-line-soft px-2 text-right text-micro font-medium text-muted-foreground tabular-nums">
                    {row.totalSent}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {selection ? (
        <PairMessagesSheet
          messages={pairMessages}
          onClose={() => onSelectEdgeId(null)}
          selection={selection}
        />
      ) : null}
    </div>
  );
}
