import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { MOVE_BLOCKING_CHILDREN } from "@/systems/session/mocks/session-move-fixtures";
import { SessionMoveChildrenView } from "@/systems/session/components/session-move-children-view";

export const meta = definePrototype({
  title: "Resolve child sessions before moving",
  surface: "Continue on another computer",
  route: "/sessions",
  states: [
    { id: "blocked", label: "Child sessions and an unverified stop" },
    { id: "refreshing", label: "Refreshing the list" },
    { id: "failed", label: "Partial list" },
    { id: "stopping", label: "Waiting for sessions to stop" },
    { id: "stop-failed", label: "Stop failed" },
  ],
});

export default function SessionMoveChildrenPrototype({ state }: PrototypeProps) {
  return (
    <SessionMoveChildrenView
      items={state === "stopping" ? [] : MOVE_BLOCKING_CHILDREN}
      fetching={state === "refreshing"}
      failed={state === "failed"}
      pending={false}
      error={
        state === "stop-failed"
          ? "Couldn’t verify that this session stopped. Retry the stop."
          : null
      }
      onClose={() => undefined}
    />
  );
}
