/**
 * The handoff transcript from real parts: user turns, agent turns, a "Worked for" fold over
 * `ToolCallRow`s, and a tail for dividers, receipts, markers and the working line.
 */
import { FileCode, MonitorUp, Pencil, SquareTerminal } from "@compozy/ui/icons";
import { Fragment, useState, type ReactNode } from "react";

import { ToolCallRow, TranscriptDisclosure, type ToolCallStatus } from "@compozy/ui";

import { AgentTurn, TranscriptColumn, UserTurn, WorkingLine } from "../always-on-agents-shared/transcript";

export interface HandoffTool {
  id: string;
  /** `move`: the agent's move proposal (`compozy__session_computer_move_propose`). */
  kind: "read" | "run" | "edit" | "move";
  verb: string;
  object: string;
  status: ToolCallStatus;
  additions?: number;
  deletions?: number;
}

export type HandoffTurn =
  | { id: string; role: "user"; text: string }
  | { id: string; role: "agent"; text: string; tools?: readonly HandoffTool[]; worked?: string };

const TOOL_ICON = { read: FileCode, run: SquareTerminal, edit: Pencil, move: MonitorUp } as const;

export function HandoffToolRow({ tool }: { tool: HandoffTool }) {
  const hasStat = tool.additions !== undefined;
  return (
    <ToolCallRow
      icon={TOOL_ICON[tool.kind]}
      preview={tool.object}
      previewVariant="chip"
      stat={
        hasStat ? (
          <>
            <span className="font-medium text-success">+{tool.additions}</span>
            <span className="font-medium text-destructive">−{tool.deletions}</span>
          </>
        ) : undefined
      }
      statLabel={
        hasStat ? `${tool.additions} additions, ${tool.deletions} deletions` : undefined
      }
      status={tool.status}
      toolName={tool.verb}
    />
  );
}

function ToolRows({ tools }: { tools: readonly HandoffTool[] }) {
  return (
    <div className="flex flex-col gap-0.5">
      {tools.map(tool => (
        <HandoffToolRow key={tool.id} tool={tool} />
      ))}
    </div>
  );
}

export function AgentBlock({ turn }: { turn: Extract<HandoffTurn, { role: "agent" }> }) {
  const [open, setOpen] = useState(true);
  const tools = turn.tools ?? [];
  return (
    <div className="flex flex-col gap-3">
      {turn.worked ? (
        <div className="flex flex-col gap-1.5">
          <TranscriptDisclosure
            expanded={open}
            icon={null}
            label={turn.worked}
            onToggle={() => setOpen(value => !value)}
            variant="turn"
          />
          {open && tools.length > 0 ? <ToolRows tools={tools} /> : null}
        </div>
      ) : tools.length > 0 ? (
        <ToolRows tools={tools} />
      ) : null}
      <AgentTurn>{turn.text}</AgentTurn>
    </div>
  );
}

export interface HandoffTranscriptProps {
  turns: readonly HandoffTurn[];
  /** Rows before the turns: a failure notice, or the earlier conversation and the move divider. */
  head?: ReactNode;
  /** Rows after the turns: a move divider, receipts or markers. */
  tail?: ReactNode;
  /** Rows right after one turn, keyed by turn id: a receipt where the agent asked. */
  rowsAfter?: Readonly<Record<string, ReactNode>>;
  /** Shows "{who} is working" last. */
  workingLabel?: string | null;
}

export function HandoffTranscript({
  turns,
  head,
  tail,
  rowsAfter,
  workingLabel = null,
}: HandoffTranscriptProps) {
  return (
    <TranscriptColumn>
      {head}
      {turns.map(turn => (
        <Fragment key={turn.id}>
          {turn.role === "user" ? (
            <UserTurn>{turn.text}</UserTurn>
          ) : (
            <AgentBlock turn={turn} />
          )}
          {rowsAfter?.[turn.id]}
        </Fragment>
      ))}
      {tail}
      {workingLabel ? <WorkingLine who={workingLabel} /> : null}
    </TranscriptColumn>
  );
}
