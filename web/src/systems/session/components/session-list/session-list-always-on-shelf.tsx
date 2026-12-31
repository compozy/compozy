import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Bot, TriangleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Empty } from "@compozy/ui";

import { emptyForScope } from "@/systems/profiles";

import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { AlwaysOnAddPicker } from "../always-on/always-on-add-picker";
import { SessionListComputerNote } from "./session-list-computer-note";

/**
 * The computers the Always-on shelf leaves out (US-002 EC-2): their daemon predates
 * `kind=always_on`, so reading them would list their whole catalog. Each says so above the body.
 */
export function SessionListAlwaysOnOlderComputers({
  computers,
  testIdPrefix,
}: {
  computers: readonly { id: string; name: string }[];
  testIdPrefix: string;
}) {
  const locale = useLocale();
  if (computers.length === 0) return null;
  return computers.map(computer => (
    <SessionListComputerNote
      icon={TriangleAlert}
      key={computer.id}
      testId={`${testIdPrefix}-always-on-older-${computer.id}`}
    >
      {computer.name} {m.session_sidebar_always_on_shelf_older_computer({}, { locale })}
    </SessionListComputerNote>
  ));
}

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
