import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { CalendarClock, Hash, Info, ShieldCheck } from "@compozy/ui/icons";

import { cn, PropertyRowSkeleton, Skeleton, SkeletonText } from "@compozy/ui";

import { RailSection } from "./automation-rail-section";

const railSkeletonSectionsForLocale = (locale = getLocale()) =>
  ({
    job: [
      { title: m.automation_details({}, { locale }), icon: Info, rows: 5 },
      { title: m.automation_schedule({}, { locale }), icon: CalendarClock, rows: 4 },
      { title: m.automation_reliability({}, { locale }), icon: ShieldCheck, rows: 2 },
      { title: m.automation_identity({}, { locale }), icon: Hash, rows: 2 },
    ],
    trigger: [
      { title: m.automation_details({}, { locale }), icon: Info, rows: 5 },
      { title: m.automation_reliability({}, { locale }), icon: ShieldCheck, rows: 2 },
      { title: m.automation_identity({}, { locale }), icon: Hash, rows: 2 },
    ],
  }) as const;

/**
 * The facts rail while the automation loads: the one card with the bands its kind has, each with
 * its real title over property rows, and the Inspect line below.
 */
export function AutomationRailSkeleton({
  kind,
  className,
  ...props
}: Omit<ComponentProps<"aside">, "children"> & { kind: "job" | "trigger" }) {
  const locale = useLocale();

  return (
    <aside aria-hidden="true" className={cn("flex flex-col gap-2", className)} {...props}>
      <div className="overflow-hidden rounded-lg bg-card shadow-card">
        {railSkeletonSectionsForLocale(locale)[kind].map(section => (
          <RailSection icon={section.icon} key={section.title} title={section.title}>
            <PropertyRowSkeleton count={section.rows} />
          </RailSection>
        ))}
      </div>
      <div className="flex items-center justify-between gap-2 px-1 pt-0.5">
        <Skeleton className="h-button-xs w-20" />
        <span className="font-mono text-badge">
          <SkeletonText className="w-40" />
        </span>
      </div>
    </aside>
  );
}
