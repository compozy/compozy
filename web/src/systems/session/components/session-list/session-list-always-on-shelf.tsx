import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Bot, TriangleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Empty } from "@compozy/ui";

import { emptyForScope } from "@/systems/profiles";

import type { MultiComputerPinnedRead } from "../../hooks/use-multi-computer-pinned";
import { sessionListShelfNoun } from "../../lib/session-list-shelf";
import { AlwaysOnAddPicker } from "../always-on/always-on-add-picker";
import { SessionListComputerNote } from "./session-list-computer-note";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListPinnedRows, type SessionListPinnedProps } from "./session-list-pinned";

/**
 * The Always-on shelf's body (US-007): the always-on main sessions in scope on every computer in
 * view, flat, each with its location line, in the list's order. A computer whose daemon predates
 * the shelf says so instead of listing its whole catalog; none shows the empty state with Add
 * always-on agent where this list can add one.
 */
export function SessionListAlwaysOnShelf(
  props: SessionListPinnedProps & { pinned: MultiComputerPinnedRead; testId: string }
) {
  const locale = useLocale();
  const { pinned, testId, filtering, view, pinnedOverride, testIdPrefix } = props;
  const omitted = (pinned.omitted ?? []).map(computer => (
    <SessionListComputerNote
      icon={TriangleAlert}
      key={computer.id}
      testId={`${testIdPrefix}-always-on-older-${computer.id}`}
    >
      {computer.name} {m.session_sidebar_always_on_shelf_older_computer({}, { locale })}
    </SessionListComputerNote>
  ));
  if (pinned.failed && pinned.sessions.length === 0) {
    return (
      <>
        <GroupLoadFailure retryTestId={`${testId}-retry`} onRetry={pinned.retry} />
        {omitted}
      </>
    );
  }
  if (pinned.sessions.length === 0 && !pinned.more) {
    const noun = filtering
      ? m.session_sidebar_matching_always_on_agents({}, { locale })
      : sessionListShelfNoun("always_on", locale);
    // Several computers or a remote one add from their own lists, as the toolbar's `+` does.
    const canAdd = !filtering && !pinnedOverride && !view.readOnly;
    return (
      <>
        <Empty
          action={
            canAdd ? (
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
          title={`${emptyForScope(noun, view.scopeLabel, locale)}.`}
        />
        {omitted}
      </>
    );
  }
  return (
    <div data-testid={testId}>
      <SessionListPinnedRows {...props} flat pinnedSection={false} />
      {omitted}
    </div>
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
