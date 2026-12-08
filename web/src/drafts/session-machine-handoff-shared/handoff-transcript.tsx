/**
 * The handoff transcript from real parts: user turns, agent turns, a "Worked for" fold over
 * `ToolCallRow`s, and a tail for dividers, receipts, markers and the working line.
 */
import { FileCode, Pencil, SquareTerminal } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { ToolCallRow, TranscriptDisclosure, type ToolCallStatus } from "@compozy/ui";

import { AgentTurn, TranscriptColumn, UserTurn, WorkingLine } from "../always-on-agents-shared/transcript";

export interface HandoffTool {
  id: string;
  kind: "read" | "run" | "edit";
  verb: string;
  object: string;
  status: ToolCallStatus;
  additions?: number;
  deletions?: number;
}

export type HandoffTurn =
  | { id: string; role: "user"; text: string }
  | { id: string; role: "agent"; text: string; tools?: readonly HandoffTool[]; worked?: string };

const TOOL_ICON = { read: FileCode, run: SquareTerminal, edit: Pencil } as const;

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

function AgentBlock({ turn }: { turn: Extract<HandoffTurn, { role: "agent" }> }) {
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
  /** Rows after the turns: a move divider, receipts or markers. */
  tail?: ReactNode;
  /** Shows "{who} is working" last. */
  workingLabel?: string | null;
}

export function HandoffTranscript({ turns, tail, workingLabel = null }: HandoffTranscriptProps) {
  return (
    <TranscriptColumn>
      {turns.map(turn =>
        turn.role === "user" ? (
          <UserTurn key={turn.id}>{turn.text}</UserTurn>
        ) : (
          <AgentBlock key={turn.id} turn={turn} />
        )
      )}
      {tail}
      {workingLabel ? <WorkingLine who={workingLabel} /> : null}
    </TranscriptColumn>
  );
}
