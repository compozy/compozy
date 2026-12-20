import { Button, cn } from "@compozy/ui";

/**
 * Attention toast content. One anatomy for all three kinds: mark, what
 * happened, and where it happened. The toast body itself is the jump, so
 * needs-you toasts carry no buttons — only the coalesced completion has an
 * action, because its landing is a list rather than a session.
 */

export function ToastFrame({
  mark,
  title,
  body,
  meta,
  action,
  onActivate,
  testId,
}: {
  mark: React.ReactNode;
  title: string;
  body?: string;
  meta: string;
  action?: { label: string; onClick: () => void };
  onActivate?: () => void;
  testId: string;
}) {
  return (
    <div
      data-testid={testId}
      className="pointer-events-auto relative flex w-full items-start gap-2.5 rounded-lg bg-popover p-3 text-start shadow-pop"
    >
      {mark}
      <span className="flex min-w-0 flex-1 flex-col gap-0.5 wrap-anywhere">
        {onActivate ? (
          // The title's stretched overlay makes the whole card the jump without
          // nesting the action button inside another interactive element.
          <button
            type="button"
            onClick={onActivate}
            className={cn(
              "line-clamp-2 text-start text-small-body font-semibold text-fg-strong focus-visible:outline-none",
              "after:absolute after:inset-0 after:rounded-lg focus-visible:after:shadow-focus-ring"
            )}
          >
            {title}
          </button>
        ) : (
          <span className="line-clamp-2 text-small-body font-medium text-fg-strong">{title}</span>
        )}
        {body ? <span className="line-clamp-2 text-small-body text-fg">{body}</span> : null}
        {meta ? (
          <span className="mt-0.5 font-mono text-eyebrow text-muted-foreground">{meta}</span>
        ) : null}
        {action ? (
          <span className="relative z-10 mt-1.5 flex">
            <Button
              className="h-auto min-h-8 max-w-full whitespace-normal"
              size="sm"
              variant="secondary"
              onClick={action.onClick}
            >
              {action.label}
            </Button>
          </span>
        ) : null}
      </span>
    </div>
  );
}
