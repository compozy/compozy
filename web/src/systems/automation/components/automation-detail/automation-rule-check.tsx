import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { FileText, Globe, Plug, Puzzle, SquareTerminal, type LucideIcon } from "@compozy/ui/icons";

import type { AutomationCheckTest } from "../../hooks/use-automation-checks";
import {
  automationCheckChoice,
  checkChoiceLabel,
  checkSubject,
  type AutomationCheckChoice,
} from "../../lib/automation-precheck";
import type { AutomationPrecheck } from "../../types";
import { CheckTestLine } from "../automation-form/check-first/check-test-line";
import { RuleCode, RuleHeadline, RuleSubLine } from "./automation-rule-text";
import { RuleRow } from "./automation-rule-row";

const CHECK_ICONS: Record<Exclude<AutomationCheckChoice, "none">, LucideIcon> = {
  script: SquareTerminal,
  http: Globe,
  file: FileText,
  mcp: Plug,
  extension: Puzzle,
};

/** Check first: what the schedule reads before each run, and a test that changes nothing. */
export function AutomationRuleCheck({
  check,
  test,
}: {
  check: AutomationPrecheck;
  test?: AutomationCheckTest;
}) {
  const locale = useLocale();
  const choice = automationCheckChoice(check);
  if (choice === "none") return null;
  return (
    <RuleRow data-testid="automation-rule-check" label={m.automation_check_first({}, { locale })}>
      <RuleHeadline icon={CHECK_ICONS[choice]}>{checkChoiceLabel(choice, locale)}</RuleHeadline>
      <RuleSubLine>
        <RuleCode>{checkSubject(check)}</RuleCode>
        {" · "}
        {m.automation_check_first_line({}, { locale })}
      </RuleSubLine>
      {test ? (
        <CheckTestLine
          className="mt-2.5 overflow-hidden rounded-md border border-line-soft"
          test={test}
        />
      ) : null}
    </RuleRow>
  );
}
