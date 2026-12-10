import { useSessionMoveStatus } from "../hooks/use-session-move-status";
import { SessionStatusLine, type SessionStatusLineProps } from "./session-status-line";

export type SessionMoveStatusLineProps = Omit<SessionStatusLineProps, "move" | "movedTo">;

/**
 * The session status line with the move words (`_uiux.md` S3, S8): "Moves to {B} after this
 * turn" with Cancel, "Move to {B} needs your review" with Review, "Moving to {B}…", "Waiting for
 * {B} to start the session", and "Moved to {B}" on the archived copy.
 */
export function SessionMoveStatusLine({ session, ...props }: SessionMoveStatusLineProps) {
  const { move, movedTo } = useSessionMoveStatus(session);
  return <SessionStatusLine {...props} move={move} movedTo={movedTo} session={session} />;
}
