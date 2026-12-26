import type { ReactNode } from "react";

/**
 * Below a side chat question that got no answer: what happened, the cause the daemon gave, and
 * what the operator can do about it.
 */
export function SessionSideQuestionNotice({
  message,
  detail = null,
  actions = null,
}: {
  message: string;
  detail?: string | null;
  actions?: ReactNode;
}) {
  return (
    <div
      className="flex max-w-full min-w-0 flex-col items-end gap-2 pt-1 text-end text-small-body wrap-anywhere"
      data-testid="side-chat-question-notice"
      role="alert"
    >
      <div className="flex min-w-0 flex-col gap-0.5">
        <p className="text-pretty text-destructive">{message}</p>
        {detail ? (
          <p className="line-clamp-3 text-pretty text-muted-foreground" title={detail}>
            {detail}
          </p>
        ) : null}
      </div>
      {actions ? <div className="flex items-center gap-1.5">{actions}</div> : null}
    </div>
  );
}
