/** The sentence of a trigger that starts from a ready template. */
import type { AutomationSentence } from "@/systems/automation/lib/automation-sentence";

import { PROJECT } from "../always-on-parity-shared/world";
import type { AUTOMATION_COPY } from "./copy";
import type { TemplateId } from "./filter-rules";

export function triggerSentence(
  t: (typeof AUTOMATION_COPY)["en"],
  template: TemplateId,
  agent: string
): AutomationSentence {
  return [
    { text: template === "file" ? t.whenFile : t.whenIssue, emphasis: true },
    { text: t.ask, emphasis: false },
    { text: agent, emphasis: true },
    { text: t.inProject, emphasis: false },
    { text: PROJECT, emphasis: true },
    { text: ".", emphasis: false },
  ];
}
