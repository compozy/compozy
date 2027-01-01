import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { FlaskConical, RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { Button, cn, Spinner, StateGlyph } from "@compozy/ui";

import type { AutomationCheckTest } from "../../../hooks/use-automation-checks";
import type { CheckTestOutcome } from "../../../lib/automation-check-results";

interface CheckTestLineProps extends Omit<ComponentProps<"div">, "children"> {
  test: AutomationCheckTest;
  /** Why the check cannot be tested now. It replaces the line about the test. */
  disabledReason?: string;
}

function OutcomeMark({ outcome }: { outcome: CheckTestOutcome }) {
  if (outcome.kind === "problem") {
    return <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-warning" />;
  }
  return <StateGlyph state={outcome.kind === "start" ? "done" : "idle"} />;
}

/** Test now, and what the last test found. A test starts nothing and saves nothing. */
export function CheckTestLine({ test, disabledReason, className, ...props }: CheckTestLineProps) {
  const locale = useLocale();
  const outcome = disabledReason ? null : test.outcome;
  const idleText = disabledReason ?? m.automation_check_test_note({}, { locale });
  return (
    <div className={cn("border-t border-line-soft", className)} {...props}>
      <div className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-2 px-3.5 py-2.5">
        <div
          className="flex min-w-0 flex-1 basis-48 items-center gap-2 text-small-body"
          data-testid="automation-check-test-result"
          role="status"
        >
          {test.pending ? <Spinner className="size-3.5" /> : null}
          {outcome ? <OutcomeMark outcome={outcome} /> : null}
          <span
            className={cn("min-w-0 text-pretty", outcome ? "text-fg" : "text-muted-foreground")}
          >
            {test.pending
              ? m.automation_check_testing({}, { locale })
              : (outcome?.text ?? idleText)}
          </span>
        </div>
        <Button
          data-testid="automation-check-test"
          disabled={test.pending || disabledReason !== undefined}
          onClick={test.run}
          size="sm"
          type="button"
          variant="secondary"
        >
          {outcome ? <RefreshCw aria-hidden="true" /> : <FlaskConical aria-hidden="true" />}
          {m.automation_check_test_now({}, { locale })}
        </Button>
      </div>
      {outcome?.detail && !test.pending ? (
        <p className="border-t border-line-soft px-3.5 py-2.5 text-small-body wrap-anywhere text-muted-foreground">
          {outcome.detail}
        </p>
      ) : null}
    </div>
  );
}
