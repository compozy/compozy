import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Bot } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Empty } from "@compozy/ui";

import { emptyForScope } from "@/systems/profiles";

import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { AlwaysOnAddPicker } from "../always-on/always-on-add-picker";

/**
 * The Always-on shelf with no agent in scope (US-002 EC-1): the empty state, with Add always-on
 * agent where this list can add one. Several computers or a remote one add from their own lists,
 * as the toolbar's `+` does.
 */
export function SessionListAlwaysOnEmpty({
  view,
  canAdd,
  testIdPrefix,
}: {
  view: SessionListViewModel;
  canAdd: boolean;
  testIdPrefix: string;
}) {
  const locale = useLocale();
  const testId = `${testIdPrefix}-always-on-agents`;
  return (
    <Empty
      action={
        canAdd && !view.readOnly ? (
          <AddAlwaysOnAgent
            target={
              view.focusedWorkspaceId
                ? { place: view.focusedWorkspaceId, name: view.focusedScopeName }
                : null
            }
            testId={`${testId}-add`}
          />
        ) : undefined
      }
      className="px-3 py-8"
      data-testid={`${testId}-empty`}
      fill={false}
      icon={Bot}
      size="compact"
      title={`${emptyForScope(sessionListShelfNoun("always_on", locale), view.scopeLabel, locale)}.`}
    />
  );
}

/** Add always-on agent, opening the same picker as the list's `+` over this button. */
function AddAlwaysOnAgent({
  target,
  testId,
}: {
  target: Parameters<typeof AlwaysOnAddPicker>[0]["target"];
  testId: string;
}) {
  const locale = useLocale();
  const [adding, setAdding] = useState(false);
  return (
    <span className="relative inline-flex">
      <Button
        data-testid={testId}
        onClick={() => setAdding(true)}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.session_sidebar_add_always_on_agent({}, { locale })}
      </Button>
      {adding ? <AlwaysOnAddPicker onOpenChange={setAdding} target={target} /> : null}
    </span>
  );
}
