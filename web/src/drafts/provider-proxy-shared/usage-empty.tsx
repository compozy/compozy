/** Usage without a list: turned off, no provider, or a failed read. */
import { CircleAlert, Gauge } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

import type { EmptyReason } from "./hooks/use-usage-accounts";

const COPY: Record<EmptyReason, { title: string; description?: string; action?: string }> = {
  off: { title: "Provider usage is turned off", action: "Open settings" },
  "no-providers": {
    title: "No providers to show",
    description: "Configure a provider to see its usage here.",
    action: "Open settings",
  },
  failed: { title: "Couldn't load provider usage", action: "Try again" },
};

export function UsageEmpty({ reason }: { reason: EmptyReason }) {
  const { title, description, action } = COPY[reason];
  return (
    <div className="grid min-h-56 flex-1 place-items-center px-6 py-4">
      <Empty
        action={
          <Button size="sm" variant="outline">
            {action}
          </Button>
        }
        description={description}
        icon={reason === "failed" ? CircleAlert : Gauge}
        size="compact"
        title={title}
      />
    </div>
  );
}
