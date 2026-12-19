import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, FolderLock, Search } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { Button, Empty, PAGE_CONTENT_GUTTER, cn } from "@compozy/ui";

/** Why the daemon will not hand this automation over; each reason has its own next step. */
export type AutomationDetailUnavailableReason = "missing" | "elsewhere" | "error";

const unavailableCopyForLocale = (locale = getLocale()) =>
  ({
    missing: {
      icon: Search,
      title: m.automation_automation_unavailable({}, { locale }),
      testId: "automation-detail-empty",
    },
    elsewhere: {
      icon: FolderLock,
      title: m.automation_unable_to_load_details({}, { locale }),
      testId: "automation-detail-elsewhere",
    },
    error: {
      icon: AlertCircle,
      title: m.automation_unable_to_load_details({}, { locale }),
      testId: "automation-detail-error",
    },
  }) as const satisfies Record<
    AutomationDetailUnavailableReason,
    { icon: typeof Search; title: string; testId: string }
  >;

interface AutomationDetailUnavailableProps extends Omit<ComponentProps<"div">, "children"> {
  description: string;
  reason: AutomationDetailUnavailableReason;
  onBack: () => void;
}

/** A missing, other-project or unreadable automation — always with a way back. */
export function AutomationDetailUnavailable({
  className,
  description,
  reason,
  onBack,
  ...props
}: AutomationDetailUnavailableProps) {
  const locale = useLocale();

  const copy = unavailableCopyForLocale(locale)[reason];
  return (
    <div
      className={cn(
        PAGE_CONTENT_GUTTER,
        "flex min-h-0 flex-1 items-center justify-center py-10",
        className
      )}
      data-testid={copy.testId}
      {...props}
    >
      <Empty
        action={
          <Button onClick={onBack} size="sm" type="button" variant="neutral">
            {m.automation_back_to_automations({}, { locale })}
          </Button>
        }
        className="max-w-md"
        description={description}
        framed
        icon={copy.icon}
        title={copy.title}
      />
    </div>
  );
}
