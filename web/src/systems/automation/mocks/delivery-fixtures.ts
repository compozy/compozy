import type { AutomationDeliveryMode } from "../lib/automation-drafts";
import type { AutomationStart } from "../lib/automation-sentence";

export const deliveryFixtures = {
  act: { start: "schedule", value: "act" },
  check: { start: "schedule", value: "check" },
  report: { start: "schedule", value: "report_always" },
  event: { start: "event", value: "check" },
  webhook: { start: "webhook", value: "check" },
} satisfies Record<string, { start: AutomationStart; value: AutomationDeliveryMode }>;
