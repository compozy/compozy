import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";

import type { SourceProblem } from "./source-change";

/** Why a change of the connection is not visible, in one sentence. */
export function sourceProblemText(problem: SourceProblem, locale: Locale): string {
  return problem.kind === "refused"
    ? problem.message
    : m.credentials_change_unanswered({}, { locale });
}
