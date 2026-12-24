/** A session opened from a search: Find in conversation is on, at the message, with the words. */
import { useEffect, useRef, useState } from "react";

import { SessionFindBar } from "@/systems/session/components/session-find-bar";

import { DraftComposer, TranscriptColumn } from "../always-on-agents-shared/transcript";
import { useFindModel, type FindMode } from "./hooks/use-find-model";
import { Turn, WordMarks } from "./turns";
import type { CorpusSession } from "./types";

export interface SearchedConversationProps {
  entry: CorpusSession;
  text: string;
  sequence: number | null;
  mode?: FindMode;
  /** Find in conversation is open. */
  finding?: boolean;
}

export function SearchedConversation({
  entry,
  text,
  sequence,
  mode = "words",
  finding = true,
}: SearchedConversationProps) {
  const root = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(finding && text !== "");
  const model = useFindModel({
    entry,
    initialText: text,
    initialSequence: sequence,
    initialMode: mode,
  });
  const active = model.active === null ? null : String(model.active);
  useEffect(() => {
    if (!open || active === null) return;
    root.current
      ?.querySelector(`[data-message-id="${active}"]`)
      ?.scrollIntoView({ block: "center" });
  }, [active, open]);
  const archived = entry.session.archived_at !== null;
  return (
    <div className="flex min-h-0 flex-1 flex-col" ref={root}>
      {open ? (
        <>
          <SessionFindBar
            agentName={entry.session.agent_name ?? ""}
            find={model.find}
            onClose={() => setOpen(false)}
            resolveMatchSegments={match => model.segmentsOf(match.sequence)}
          />
          {model.needles.map(word => (
            <WordMarks active={active} key={word} root={root} word={word} />
          ))}
        </>
      ) : null}
      <TranscriptColumn>
        {entry.messages.map(message => (
          <div data-message-id={message.sequence} key={message.sequence}>
            <Turn message={message} />
          </div>
        ))}
      </TranscriptColumn>
      <div className="mx-auto w-full max-w-3xl px-6 pb-5">
        <DraftComposer
          disabled={archived}
          placeholder={
            archived ? "Unarchive this session to send a message" : "Message this session"
          }
        />
      </div>
    </div>
  );
}
