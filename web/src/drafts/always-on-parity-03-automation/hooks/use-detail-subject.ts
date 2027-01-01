import { useLocale } from "@compozy/i18n/react";

import { toAutomationView } from "@/systems/automation/lib/automation-view";

import { useDraftCopy } from "../../always-on-parity-shared/hooks/use-draft-copy";
import { AUTOMATION_COPY } from "../copy";
import type { TemplateId } from "../filter-rules";
import { triggerSentence } from "../trigger-sentence";
import { CONTEXT, lateOrdersJob, templateTrigger } from "../world";

export type DetailSubject = "job" | TemplateId;

/** The automation of the page, as the production view model gives it. */
export function useDetailSubject(subject: DetailSubject, enabled: boolean) {
  const t = useDraftCopy(AUTOMATION_COPY);
  const locale = useLocale();
  const entity =
    subject === "job" ? { ...lateOrdersJob(t), enabled } : templateTrigger(t, subject, enabled);
  const view = toAutomationView(entity, CONTEXT, locale);
  if (subject === "job") return { entity, view };
  const agent = CONTEXT.agentLabel?.(entity.agent_name ?? "") ?? "";
  return { entity, view: { ...view, sentence: triggerSentence(t, subject, agent) } };
}
