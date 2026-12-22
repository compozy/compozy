import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { List, PanelTop, UsersRound } from "@compozy/ui/icons";

import { DropdownMenuSeparator } from "@compozy/ui";

import {
  SESSION_LIST_ALWAYS_ON_PLACEMENTS,
  type SessionListAlwaysOnPlacement,
} from "../lib/session-list-preferences";
import { SECTION_DIVIDER } from "../lib/session-menu-choice-class";
import { ChoiceSection, type ChoiceItem } from "./session-view-options-choice-section";

const ALWAYS_ON_ITEMS: Record<SessionListAlwaysOnPlacement, ChoiceItem> = {
  inline: { label: m.session_sidebar_always_on_inline, icon: List },
  strip: { label: m.session_sidebar_always_on_strip, icon: UsersRound },
  drawer: { label: m.session_sidebar_always_on_drawer, icon: PanelTop },
};

/** View options' "Always-on agents" radio group (US-001): the window's own placement. */
export function AlwaysOnPlacementSection({
  value,
  onValueChange,
  testId,
}: {
  value: SessionListAlwaysOnPlacement;
  onValueChange: (value: SessionListAlwaysOnPlacement) => void;
  testId: string;
}) {
  const locale = useLocale();
  return (
    <>
      <DropdownMenuSeparator className={SECTION_DIVIDER} />
      <ChoiceSection
        items={ALWAYS_ON_ITEMS}
        label={m.session_sidebar_always_on_agents({}, { locale })}
        onValueChange={onValueChange}
        options={SESSION_LIST_ALWAYS_ON_PLACEMENTS}
        testId={`${testId}-always-on`}
        value={value}
      />
    </>
  );
}
