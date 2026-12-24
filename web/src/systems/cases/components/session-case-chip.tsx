/**
 * The case of a session, in the head of its window. It opens what the inspector row opens. The head
 * renders outside the window's scope, so the window reads the cases and hands them over.
 */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { Route } from "@compozy/ui/icons";

import { buttonVariants, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { SessionCases } from "../hooks/use-session-cases";
import { plural } from "../lib/format";
import { caseTitle } from "../lib/labels";
import { CaseStateLabel } from "./outcome-mark";
import { UntrustedText } from "./untrusted-text";

const CHIP = buttonVariants({ size: "sm", variant: "quiet", className: "shrink-0" });

export function SessionCaseChip({
  cases,
  sessionId,
}: {
  cases: SessionCases | null;
  sessionId: string;
}) {
  const locale = useLocale();
  if (!cases) return null;
  const { first, total } = cases;
  if (total > 1) {
    return (
      <Link
        className={CHIP}
        data-testid="session-case-chip"
        search={{ session: sessionId }}
        to="/cases"
      >
        <Route aria-hidden="true" />
        {plural(total, m.cases_list_total_one, m.cases_list_total_other, locale)}
      </Link>
    );
  }
  const title = caseTitle(first, locale);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Link
            aria-label={m.cases_chip_name({ title }, { locale })}
            className={CHIP}
            data-testid="session-case-chip"
            params={{ id: first.id }}
            search={{ attempt: first.session_attempt_id, session: sessionId }}
            to="/cases/$id"
          />
        }
      >
        <Route aria-hidden="true" />
        {m.cases_title_case({}, { locale })}
      </TooltipTrigger>
      <TooltipContent className="max-w-80 flex-col items-start text-wrap" side="bottom">
        <UntrustedText>{title}</UntrustedText>
        <CaseStateLabel data={first} />
      </TooltipContent>
    </Tooltip>
  );
}
