import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { RestartDesk } from "../restart-continuity-shared/restart-desk";
import {
  SessionTerminalsControl,
  type SessionTerminalEntry,
} from "../restart-continuity-shared/session-terminals";
import { goToDraft, goToState } from "../swarm-shared/go-to-state";

export const meta = definePrototype({
  title: "Session terminals",
  spec: "2027-01-01-restart-continuity",
  surface: "U4",
  route: "/",
  states: [
    { id: "before", label: "Before the restart" },
    { id: "menu", label: "The menu of a dev server" },
    { id: "turned-off", label: "Start again is off" },
    { id: "after", label: "After the restart" },
    { id: "ended-menu", label: "The menu of an ended terminal" },
    { id: "problem", label: "The dev server did not return" },
    { id: "many", label: "Many ended terminals" },
    { id: "closed", label: "The list is closed" },
    { id: "empty", label: "No terminals" },
  ],
});

const BUN: SessionTerminalEntry = {
  id: "bun",
  title: "bun dev",
  state: "running",
  detail: "Starts again after a restart",
  time: "12m",
  startsAgain: true,
};
const SHELL: SessionTerminalEntry = {
  id: "shell",
  title: "zsh",
  state: "idle",
  detail: "storefront",
  time: "25m",
};
const TESTS: SessionTerminalEntry = {
  id: "tests",
  title: "go test ./...",
  state: "running",
  detail: "storefront",
  time: "4m",
};
const TESTS_ENDED: SessionTerminalEntry = {
  ...TESTS,
  state: "ended",
  detail: "Ended by a restart",
  time: "15:02",
  canRunAgain: true,
};
const SHELL_ENDED: SessionTerminalEntry = {
  ...SHELL,
  state: "ended",
  detail: "Ended by a restart",
  time: "15:02",
  canRunAgain: true,
};
const OLD = [
  ["pnpm build", "Jan 2"],
  ["pnpm lint", "Jan 2"],
  ["npx playwright test --shard=1/4 --project=chromium", "Jan 1"],
  ["python scripts/backfill_orders.py", "Jan 1"],
  ["pnpm storybook", "Dec 31"],
].map(([title, time], index): SessionTerminalEntry => ({
  id: `old-${index}`,
  title: title!,
  state: "ended",
  detail: "Ended by a restart",
  time: time!,
  canRunAgain: true,
}));

const AFTER = [{ ...BUN, time: "1m" }, TESTS_ENDED, SHELL_ENDED];

const LISTS: Record<string, readonly SessionTerminalEntry[]> = {
  before: [BUN, TESTS, SHELL],
  menu: [BUN, TESTS, SHELL],
  "turned-off": [{ ...BUN, startsAgain: false }, TESTS, SHELL],
  after: AFTER,
  "ended-menu": AFTER,
  problem: [
    {
      ...BUN,
      state: "problem",
      detail: "Did not start again: port 5173 is in use",
      time: "15:02",
      canRunAgain: true,
    },
    TESTS_ENDED,
    SHELL_ENDED,
  ],
  many: [...AFTER, ...OLD],
  closed: AFTER,
  empty: [],
};

const TERMINAL = "restart-continuity-03-ended-terminal";

export default function SessionTerminalsDraft({ state }: PrototypeProps) {
  return (
    <RestartDesk
      terminalControl={
        <SessionTerminalsControl
          defaultOpen={state !== "closed"}
          entries={LISTS[state] ?? AFTER}
          key={state}
          menuFor={state === "menu" ? "bun" : state === "ended-menu" ? "tests" : undefined}
          onOpen={id =>
            goToDraft(
              TERMINAL,
              state === "problem" && id === "bun"
                ? "port-in-use"
                : id === "bun"
                  ? "server-back"
                  : id === "shell"
                    ? "shell"
                    : "saved"
            )
          }
          onRunAgain={id => (id === "bun" ? goToState("after") : goToDraft(TERMINAL, "starting"))}
        />
      }
    />
  );
}
