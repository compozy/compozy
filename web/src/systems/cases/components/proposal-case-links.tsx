/**
 * "Open case" on the picked proposals of one heartbeat. A proposal over several cases opens the
 * first one, whose page links to the others of the batch.
 */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ArrowUpRight } from "@compozy/ui/icons";

import { buttonVariants } from "@compozy/ui";

import type { ProposalCase } from "../types";
import { UntrustedText } from "./untrusted-text";

export function ProposalCaseLinks({ cases }: { cases: readonly ProposalCase[] }) {
  const locale = useLocale();
  const picked = cases.filter(
    (item, index) =>
      cases.findIndex(other => other.proposal_index === item.proposal_index) === index
  );
  return picked.map(item => (
    <Link
      aria-label={m.cases_open_case_named({ title: item.proposal_title }, { locale })}
      className={buttonVariants({ size: "xs", variant: "secondary", className: "max-w-full" })}
      data-testid="proposal-case-link"
      key={item.proposal_index}
      params={{ id: item.id }}
      search={{ attempt: item.attempt_id }}
      to="/cases/$id"
    >
      {picked.length === 1 ? (
        m.cases_open_case({}, { locale })
      ) : (
        <UntrustedText className="truncate">
          {m.cases_open_case_named({ title: item.proposal_title }, { locale })}
        </UntrustedText>
      )}
      <ArrowUpRight aria-hidden="true" />
    </Link>
  ));
}
