/** One message as the conversation draws it, and the marks of Find in conversation over it. */
import type { RefObject } from "react";

import { useSessionFindHighlights } from "@/components/assistant-ui/hooks/use-session-find-highlights";

import { AgentTurn, UserTurn } from "../always-on-agents-shared/transcript";
import type { CorpusMessage } from "./types";

/** Marks one word in the messages, with the highlights of Find in conversation. */
export function WordMarks({
  root,
  word,
  active,
}: {
  root: RefObject<HTMLElement | null>;
  word: string;
  active: string | null;
}) {
  useSessionFindHighlights(root, [word], active);
  return null;
}

function Origin({ children }: { children: string }) {
  return <span className="text-small-body text-subtle">{children}</span>;
}

export function Turn({ message }: { message: CorpusMessage }) {
  if (message.author === "operator") return <UserTurn>{message.text}</UserTurn>;
  if (typeof message.author === "object") {
    return (
      <div className="flex flex-col items-end gap-2">
        <Origin>{`From ${message.author.from}`}</Origin>
        <UserTurn>{message.text}</UserTurn>
      </div>
    );
  }
  if (!message.child) return <AgentTurn>{message.text}</AgentTurn>;
  return (
    <div className="flex flex-col gap-2">
      <Origin>{`In ${message.child.title}`}</Origin>
      <AgentTurn>{message.text}</AgentTurn>
    </div>
  );
}
