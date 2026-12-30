import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { deliveryFixtures } from "../../../mocks/delivery-fixtures";
import { AutomationDelivery } from "./automation-delivery";

export const meta = definePrototype({
  title: "Always-on automation delivery",
  surface: "Automation editor",
  route: "/automations",
  states: [
    { id: "act", label: "Do the work" },
    { id: "check", label: "Check quietly" },
    { id: "report", label: "Always send a report" },
    { id: "event", label: "Event" },
    { id: "webhook", label: "Webhook" },
  ],
});

export default function AutomationDeliveryPrototype({ state }: PrototypeProps) {
  const fixture = deliveryFixtures[state as keyof typeof deliveryFixtures] ?? deliveryFixtures.act;
  return (
    <PageContent className="@container/automation max-w-2xl" density="compact">
      <AutomationDelivery {...fixture} onChange={() => undefined} />
    </PageContent>
  );
}
