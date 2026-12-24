import { protoHref } from "@protohq/cli";

const CONVERSATION_SLUG = "session-search-04-conversation";

/** Opens the conversation draft at the message, with the words of the search. */
export function goToMessage(sessionId: string, query: string, sequence?: number) {
  const url = new URL(protoHref(CONVERSATION_SLUG, "opened"), window.location.href);
  url.searchParams.set("session", sessionId);
  url.searchParams.set("words", query);
  if (sequence !== undefined) url.searchParams.set("sequence", String(sequence));
  window.location.assign(url);
}
