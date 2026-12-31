import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import type { SessionListShelf } from "../../lib/session-list-shelf";
import { SessionListComputerNote } from "./session-list-computer-note";

/**
 * The computers the Always-on shelf leaves out (US-002 EC-2): their daemon predates
 * `kind=always_on`, so reading them would list their whole catalog. Each says so above the body;
 * no other shelf leaves a computer out.
 */
export function SessionListAlwaysOnOlderComputers({
  shelf,
  computers,
  testIdPrefix,
}: {
  shelf: SessionListShelf;
  computers: readonly { id: string; name: string }[] | undefined;
  testIdPrefix: string;
}) {
  const locale = useLocale();
  if (shelf !== "always_on" || !computers?.length) return null;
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
