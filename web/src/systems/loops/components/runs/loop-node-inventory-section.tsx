import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { Layers } from "@compozy/ui/icons";

import { Section } from "@compozy/ui";

/** The inventory's section, shared by the live view and its skeleton so the page's frame matches. */
export function LoopNodeInventorySection({ children }: { children: ReactNode }) {
  const locale = useLocale();

  return (
    <Section
      data-testid="loop-node-inventory"
      icon={Layers}
      label={m.loops_inventory({}, { locale })}
      bodyClassName="gap-4"
    >
      {children}
    </Section>
  );
}
