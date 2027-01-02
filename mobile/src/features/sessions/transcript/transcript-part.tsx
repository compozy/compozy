import Clock from "lucide-react-native/icons/clock";
import { memo } from "react";

import { Markdown } from "@/components/ui";
import { useOptionalDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";
import { recordError } from "@/features/diagnostics/last-error";

import type { TalkTarget } from "../agent-messages/talk-target";
import { isEqual } from "../share-equal";
import { AgentMessageMark } from "../agent-messages/agent-message-mark";
import { ActivityLine } from "./activity-line";
import type { LoadAttachment } from "./attachment-thumbnail";
import { ChangesCard } from "./changes-card";
import { DayCard } from "./day-card";
import { DividerLine } from "./divider-line";
import { MessageActions } from "./message-actions";
import { AnswersCard, ReportCard, SessionMessageCard } from "./message-cards";
import { NoticeLine, ReceiptLine, TurnEndLine } from "./notice-row";
import { PartBoundary } from "./part-boundary";
import { PlanCard } from "./plan-card";
import { SubagentsRow } from "./subagents-row";
import { Thought } from "./thought-row";
import { ToolCallRow } from "./tool-call-row";
import type { TranscriptRow } from "./transcript-model";
import { UserMessage } from "./user-message";
import { WorkRow } from "./work-row";

/** What every row needs from the screen. A new object draws all rows in view again. */
export interface TranscriptView {
  /** The keys of the rows that the user opened. The list keeps them, so a row can leave the screen. */
  isOpen(key: string): boolean;
  toggle(key: string): void;
  session: SessionRef | null;
  loadAttachment: LoadAttachment;
  onQuote?(text: string): void;
  onFork?(messageId: string): void;
  /** A turn runs, so the conversation still changes. */
  forkDisabled: boolean;
  onOpenChanges?(): void;
  /** Opens the messages between agents as one conversation, at one message. */
  onOpenTalk?(target: TalkTarget): void;
}

export interface TranscriptPartProps {
  row: TranscriptRow;
  view: TranscriptView;
}

/** A live turn builds its rows again for each token, so an equal row is often a new object. */
const drawsTheSame = (previous: TranscriptPartProps, next: TranscriptPartProps) =>
  previous.view === next.view && isEqual(previous.row, next.row);

/** One row of the transcript. A row that cannot draw shows a line in its place. */
export const TranscriptPart = memo(function TranscriptPart({ row, view }: TranscriptPartProps) {
  const storage = useOptionalDataSource()?.storage;
  return (
    <PartBoundary
      row={row}
      onError={error => {
        if (storage) recordError(storage, `transcript ${row.kind}`, error);
      }}
    >
      <PartContent row={row} view={view} />
    </PartBoundary>
  );
}, drawsTheSame);

/** The content of a row, by its kind. */
// react-doctor-disable-next-line react-doctor/no-high-complexity-react-function -- One flat case for each kind of row. A split would hide a kind that has no case from the compiler.
function PartContent({ row, view }: TranscriptPartProps) {
  const open = view.isOpen(row.key);
  const onToggle = () => view.toggle(row.key);
  switch (row.kind) {
    case "user":
      return (
        <UserMessage
          row={row}
          loadAttachment={view.loadAttachment}
          open={open}
          onToggle={onToggle}
          onQuote={view.onQuote}
          onFork={view.onFork}
          forkDisabled={view.forkDisabled}
        />
      );
    case "text":
      return <Markdown>{row.text}</Markdown>;
    case "thought":
      return <Thought text={row.text} active={row.active} open={open} onToggle={onToggle} />;
    case "tool":
      return <ToolCallRow tool={row.tool} open={open} onToggle={onToggle} />;
    case "work":
      return <WorkRow row={row} isOpen={view.isOpen} onToggle={view.toggle} />;
    case "fold":
      return <ActivityLine icon={Clock} label={row.label} open={open} onToggle={onToggle} />;
    case "plan":
      return <PlanCard steps={row.steps} live={row.live} />;
    case "changes":
      return (
        <ChangesCard
          files={row.files}
          open={open}
          onToggle={onToggle}
          onOpenChanges={view.onOpenChanges}
        />
      );
    case "subagents":
      return (
        <SubagentsRow
          row={row}
          session={view.session}
          isOpen={view.isOpen}
          onToggle={view.toggle}
        />
      );
    case "mark":
      return <AgentMessageMark row={row} session={view.session} onOpen={view.onOpenTalk} />;
    case "session-message":
      return (
        <SessionMessageCard row={row} session={view.session} open={open} onToggle={onToggle} />
      );
    case "divider":
      return (
        <DividerLine row={row} open={open} onPress={row.detail === null ? undefined : onToggle} />
      );
    case "notice":
      return <NoticeLine row={row} />;
    case "turn-end":
      return <TurnEndLine row={row} />;
    case "receipt":
      return <ReceiptLine row={row} />;
    case "answer":
      return <AnswersCard row={row} />;
    case "report":
      return <ReportCard row={row} />;
    case "day-card":
      return <DayCard row={row} isOpen={view.isOpen} onToggle={view.toggle} />;
    case "actions":
      return <MessageActions text={row.text} sentAt={row.sentAt} onQuote={view.onQuote} />;
  }
}
