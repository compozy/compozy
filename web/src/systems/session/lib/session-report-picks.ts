import { createThreadStableValue } from "@compozy/client-core/transcript";

export interface ThreadMessageLike {
  role?: string;
  createdAt?: Date;
  content?: unknown;
}

function messageText(message: ThreadMessageLike) {
  if (!Array.isArray(message.content)) return "";
  return message.content
    .map(part =>
      (part as { type?: string; text?: string }).type === "text"
        ? (part as { text?: string }).text
        : ""
    )
    .join("")
    .trim();
}

const NO_PROMPTS: readonly ThreadMessageLike[] = [];

const stablePrompts = createThreadStableValue<readonly ThreadMessageLike[]>(
  (held, next) =>
    held.length === next.length &&
    held.every(
      (prompt, index) =>
        prompt.content === next[index]?.content && prompt.createdAt === next[index]?.createdAt
    )
);

/** The prompts of a thread, which record its picks. A token of a reply keeps the same list. */
export function threadPrompts(
  messages: readonly ThreadMessageLike[]
): readonly ThreadMessageLike[] {
  const prompts = messages.filter(message => message.role === "user");
  return prompts.length === 0 ? NO_PROMPTS : stablePrompts(messages, prompts);
}

/** A choice sends its title as an ordinary prompt, so that prompt is the record of the pick. */
export function pickedProposal(
  messages: readonly ThreadMessageLike[],
  proposals: readonly { title: string }[],
  reportedAt: string
): string | undefined {
  const since = Date.parse(reportedAt);
  const titles = new Set(proposals.map(proposal => proposal.title));
  for (const message of messages) {
    if (message.role !== "user") continue;
    if (message.createdAt && message.createdAt.getTime() < since) continue;
    const said = messageText(message);
    if (titles.has(said)) return said;
  }
  return undefined;
}
