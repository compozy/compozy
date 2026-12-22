import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import type { LucideIcon } from "@compozy/ui/icons";
import type * as React from "react";

import {
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  Icon,
} from "@compozy/ui";

import { SESSION_MENU_CHOICE_ITEM } from "../lib/session-menu-choice-class";

/** One radio option of a View options section: its label message and its icon. */
export type ChoiceItem = { label: typeof m.session_sidebar_created; icon: LucideIcon };

/** Sections read as blocks: the rule is the line token, not the softer one between rows. */
export const SECTION_DIVIDER = "my-1.5 bg-line";

interface ChoiceSectionProps<T extends string> {
  label: string;
  value: T;
  options: readonly T[];
  items: Record<T, ChoiceItem>;
  onValueChange: (value: T) => void;
  testId: string;
  children?: React.ReactNode;
}

/** One titled radio section; what belongs to the choice sits under it, in the same section. */
export function ChoiceSection<T extends string>({
  label,
  value,
  options,
  items,
  onValueChange,
  testId,
  children,
}: ChoiceSectionProps<T>) {
  const locale = useLocale();
  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={value} onValueChange={next => onValueChange(next as T)}>
        {options.map(option => (
          <DropdownMenuRadioItem
            className={SESSION_MENU_CHOICE_ITEM}
            data-testid={`${testId}-${option}`}
            key={option}
            value={option}
          >
            <Icon as={items[option].icon} size="sm" />
            {items[option].label({}, { locale })}
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
      {children}
    </DropdownMenuGroup>
  );
}
