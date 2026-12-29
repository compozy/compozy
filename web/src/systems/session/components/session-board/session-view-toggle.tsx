import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";

import { ToggleGroup, ToggleGroupItem } from "@compozy/ui";

import {
  SESSION_WINDOW_VIEW_MODES,
  type SessionWindowViewMode,
} from "../../lib/session-sidebar-scope";
import { SESSION_VIEW_ICONS, sessionViewLabel } from "../../lib/session-view-modes";

export interface SessionViewToggleProps {
  value: SessionWindowViewMode;
  onValueChange: (view: SessionWindowViewMode) => void;
  /** For a narrow head. The accessible names stay. */
  iconsOnly?: boolean;
}

/**
 * "List | Kanban | Map" in the session window identity zone (US-011, `_uiux.md` S3).
 * A controlled single-select group: arrow keys move focus, Enter or Space
 * selects, and an empty selection is ignored so exactly one mode stays on.
 */
export function SessionViewToggle({
  value,
  onValueChange,
  iconsOnly = false,
}: SessionViewToggleProps) {
  const locale = useLocale();

  return (
    <ToggleGroup
      aria-label={m.session_board_view({}, { locale })}
      data-testid="session-view-toggle"
      multiple={false}
      onValueChange={next => {
        const selected = SESSION_WINDOW_VIEW_MODES.find(view => view === next[0]);
        if (selected && selected !== value) onValueChange(selected);
      }}
      size="sm"
      value={[value]}
    >
      {SESSION_WINDOW_VIEW_MODES.map(view => {
        const Icon = SESSION_VIEW_ICONS[view];
        const label = sessionViewLabel(view, locale);
        return (
          <ToggleGroupItem data-testid={`session-view-toggle-${view}`} key={view} value={view}>
            <Icon aria-hidden="true" data-icon="inline-start" />
            {iconsOnly ? <span className="sr-only">{label}</span> : label}
          </ToggleGroupItem>
        );
      })}
    </ToggleGroup>
  );
}
