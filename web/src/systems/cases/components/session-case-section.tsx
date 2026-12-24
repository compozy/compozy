/**
 * The case a session worked on, in its inspector. One case opens at this session's attempt; several
 * open the list narrowed to the session. No case, or none the reader can see, shows nothing.
 */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import { SessionInspectorSection, SessionInspectorSectionHead } from "@/systems/session";

import { plural } from "../lib/format";
import { sessionCasesOptions } from "../lib/query-options";
import { CaseStateLabel } from "./outcome-mark";
import { UntrustedText } from "./untrusted-text";

const LINK =
  "min-w-0 rounded-sm text-small-body font-medium text-fg-strong underline-offset-2 hover:underline focus-visible:shadow-focus-ring focus-visible:outline-none";

export function SessionCaseSection({ sessionId }: { sessionId: string }) {
  const locale = useLocale();
  const { params } = useProfileReadScope();
  // The case screens read this computer only, so a session of another one has no case to open here.
  const remote = isRemoteComputerId(useCurrentComputerId());
  const { data } = useQuery({ ...sessionCasesOptions(sessionId, params), enabled: !remote });
  const first = data?.cases[0];
  if (remote || !data || data.total === 0 || !first) return null;
  const one = data.total === 1;
  return (
    <SessionInspectorSection data-testid="session-inspector-case">
      <SessionInspectorSectionHead>
        {one ? m.cases_title_case({}, { locale }) : m.cases_activity_cases({}, { locale })}
      </SessionInspectorSectionHead>
      {one ? (
        <div className="flex min-w-0 flex-col gap-1">
          <Link
            className={LINK}
            params={{ id: first.id }}
            search={{ attempt: first.session_attempt_id, session: sessionId }}
            to="/cases/$id"
          >
            {first.origin.accessible ? (
              <UntrustedText>{first.title}</UntrustedText>
            ) : (
              m.cases_origin_denied({}, { locale })
            )}
          </Link>
          <CaseStateLabel className="text-xs text-muted-foreground" data={first} />
        </div>
      ) : (
        <Link className={LINK} search={{ session: sessionId }} to="/cases">
          {plural(data.total, m.cases_list_total_one, m.cases_list_total_other, locale)}
        </Link>
      )}
    </SessionInspectorSection>
  );
}
