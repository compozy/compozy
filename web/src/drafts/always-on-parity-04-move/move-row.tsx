/** The row above the message field: where the agent is, and the one action for it. */
import { ArrowRight, TriangleAlert } from "@compozy/ui/icons";

import { Alert, Button, Spinner } from "@compozy/ui";

import type { MoveRowContent } from "./row-content";

export function MoveRow({ row }: { row: MoveRowContent }) {
  return (
    <div className="mx-auto w-full max-w-3xl px-3 pt-2 pb-4 sm:px-6 sm:pb-5">
      <Alert
        className="flex flex-wrap items-center gap-x-3 gap-y-2.5 px-4 py-3.5 sm:flex-nowrap"
        role="status"
        variant="neutral"
      >
        {row.busy ? (
          <Spinner className="size-4 shrink-0" />
        ) : row.attention ? (
          <span className="shrink-0 text-warning">
            <TriangleAlert aria-hidden="true" className="size-4" />
          </span>
        ) : (
          <ArrowRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        )}
        <span className="flex min-w-0 flex-1 flex-col gap-0.5 text-small-body">
          <span className="text-pretty text-fg">{row.title}</span>
          {row.line ? <span className="text-pretty text-muted-foreground">{row.line}</span> : null}
        </span>
        <Button
          className="max-sm:ms-auto"
          disabled={row.busy && row.attention === false}
          onClick={row.onAction}
          size="sm"
          type="button"
          variant={row.busy ? "secondary" : "primary"}
        >
          {row.action}
        </Button>
      </Alert>
    </div>
  );
}
