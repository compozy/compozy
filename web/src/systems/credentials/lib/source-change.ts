import { answerIsLost, failureText } from "./credential-failure";

/** What the page knows after it sent a change of the connection. */
export type SourceChange =
  | { kind: "saved" }
  | { kind: "refused"; message: string }
  /** No answer came, and the page can't see the change. The daemon can still save it. */
  | { kind: "unanswered" };

export type SourceProblem = Exclude<SourceChange, { kind: "saved" }>;

/**
 * Sends one change of the connection. After a lost answer the revision decides: a different one
 * means that the change was saved. Nothing sends the token again.
 */
export async function changeSource({
  send,
  before,
  readRevision,
  failed,
}: {
  send: () => Promise<void>;
  /** The revision that the page showed. Empty without a connection. */
  before: string;
  readRevision: () => Promise<string>;
  failed: string;
}): Promise<SourceChange> {
  try {
    await send();
    return { kind: "saved" };
  } catch (error) {
    if (!answerIsLost(error)) return { kind: "refused", message: failureText(error, failed) };
  }
  try {
    return (await readRevision()) === before ? { kind: "unanswered" } : { kind: "saved" };
  } catch {
    return { kind: "unanswered" };
  }
}
