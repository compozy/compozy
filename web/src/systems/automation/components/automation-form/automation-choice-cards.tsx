import { Lock, type LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { RadioCardGroup } from "@compozy/ui";

export interface AutomationChoice<T extends string> {
  value: T;
  icon: LucideIcon;
  title: string;
  description: ReactNode;
  /** Why the choice can't be picked; renders the card disabled with a lock line. */
  lockedReason?: string;
}

interface AutomationChoiceCardsProps<T extends string> {
  label: string;
  choices: readonly AutomationChoice<T>[];
  value: T;
  onChange: (value: T) => void;
  testIdPrefix: string;
}

/** A row of three radio cards (Starts, Does). A locked card says why instead of describing. */
export function AutomationChoiceCards<T extends string>({
  label,
  choices,
  value,
  onChange,
  testIdPrefix,
}: AutomationChoiceCardsProps<T>) {
  return (
    <RadioCardGroup
      aria-label={label}
      className="grid-cols-1 @xl/automation:grid-cols-3"
      iconWellSize="lg"
      onValueChange={onChange}
      options={choices.map(choice => ({
        value: choice.value,
        title: choice.title,
        titleClassName: "whitespace-normal",
        description:
          choice.lockedReason === undefined ? (
            choice.description
          ) : (
            <AutomationLockLine>{choice.lockedReason}</AutomationLockLine>
          ),
        icon: choice.icon,
        disabled: choice.lockedReason !== undefined,
        className: "h-full",
        "data-testid": `${testIdPrefix}-${choice.value}`,
      }))}
      value={value}
    />
  );
}

/** `🔒 Locked` / `🔒 Only events and links can reach an always-on agent`. */
export function AutomationLockLine({ children }: { children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 text-subtle">
      <Lock aria-hidden="true" className="size-3 shrink-0" />
      {children}
    </span>
  );
}
