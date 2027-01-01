import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { SquareTerminal } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { TerminalHeader } from "@/systems/terminal/components/terminal-header";
import type { TerminalInfo } from "@/systems/terminal";

import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import {
  EndedTerminalPane,
  StartsAgainMark,
  type EndedTerminalBar,
  type EndedTerminalPaneProps,
} from "../restart-continuity-shared/ended-terminal";
import { COUPON, REFUND } from "../restart-continuity-shared/fixtures";
import {
  BUN_AGAIN,
  BUN_BROKEN,
  BUN_DEV,
  BUN_DEV_ENDED,
  BUN_LINES,
  BUN_SLOW,
  COMMAND_ONLY,
  GO_TEST,
  GO_TEST_AGAIN,
  GO_TEST_LINES,
  GO_TEST_LIVE,
  GO_TEST_TAIL,
  SHELL_ENDED,
  SHELL_LINES,
  STRIPE_ENDED,
  STRIPE_LINES,
} from "../restart-continuity-shared/terminals";
import { goToDraft, goToState } from "../swarm-shared/go-to-state";

export const meta = definePrototype({
  title: "Ended terminal",
  spec: "2027-01-01-restart-continuity",
  surface: "U3",
  route: "/",
  states: [
    { id: "saved", label: "A test run that the restart ended" },
    { id: "clipped", label: "A long log: only the end" },
    { id: "not-saved", label: "After a crash: no output" },
    { id: "saving-off", label: "Saving output is off" },
    { id: "starting", label: "Starting again" },
    { id: "running-again", label: "Running again in the same window" },
    { id: "shell", label: "Your own shell" },
    { id: "server-back", label: "A dev server came back" },
    { id: "server-not-confirmed", label: "Runs, but the port is silent" },
    { id: "port-in-use", label: "Another program has the port" },
    { id: "previous-process", label: "The process from before may still run" },
    { id: "three-tries", label: "It failed three times" },
    { id: "needs-approval", label: "The permissions changed" },
    { id: "secret", label: "A command that cannot repeat" },
  ],
});

interface Scene {
  terminal: TerminalInfo;
  pane: EndedTerminalPaneProps;
  owner?: string;
  startsAgain?: boolean;
}

const FACTS = "Today at 15:02 · No exit code";
const close = () => goToDraft("restart-continuity-05-session-terminals", "closed");
const runAgain = { label: "Run again", onClick: () => goToState("starting") };
const serverAgain = { label: "Run again", onClick: () => goToState("server-back") };

const ended = (extra: Partial<EndedTerminalBar> = {}): EndedTerminalBar => ({
  glyph: "stopped",
  label: "Ended by a restart",
  facts: FACTS,
  action: runAgain,
  onClose: close,
  ...extra,
});

const SCENES: Record<string, Scene> = {
  saved: { terminal: GO_TEST, pane: { lines: GO_TEST_LINES, bar: ended() } },
  clipped: { terminal: GO_TEST, pane: { clipped: true, lines: GO_TEST_TAIL, bar: ended() } },
  "not-saved": {
    terminal: GO_TEST,
    pane: {
      lines: COMMAND_ONLY,
      empty: {
        title: "The output was not saved",
        description: "CompozyOS stopped unexpectedly, before it could keep the screen.",
      },
      bar: ended({ label: "Ended with CompozyOS" }),
    },
  },
  "saving-off": {
    terminal: GO_TEST,
    pane: {
      lines: COMMAND_ONLY,
      empty: {
        title: "The output was not saved",
        description: "You turned off saving terminal output.",
        action: (
          <Button className="mt-1.5" size="sm" type="button" variant="neutral">
            Open Terminal settings
          </Button>
        ),
      },
      bar: ended(),
    },
  },
  starting: {
    terminal: GO_TEST_LIVE,
    pane: { lines: GO_TEST_LINES, bar: { glyph: "running", label: "Starting again…" } },
  },
  "running-again": {
    terminal: GO_TEST_LIVE,
    pane: {
      lines: GO_TEST_LINES,
      divider: "Started again at 15:03",
      fresh: GO_TEST_AGAIN,
      cursor: true,
    },
  },
  shell: {
    terminal: SHELL_ENDED,
    owner: "",
    pane: {
      lines: SHELL_LINES,
      bar: ended({
        facts: "Today at 15:02",
        action: { label: "New shell here", onClick: () => goToState("running-again") },
      }),
    },
  },
  "server-back": {
    terminal: BUN_DEV,
    startsAgain: true,
    pane: {
      lines: BUN_LINES,
      divider: "Started again after the restart, 15:02",
      fresh: BUN_AGAIN,
      cursor: true,
    },
  },
  "server-not-confirmed": {
    terminal: BUN_DEV,
    startsAgain: true,
    pane: {
      lines: BUN_LINES,
      divider: "Started again after the restart, 15:02",
      fresh: BUN_SLOW,
      cursor: true,
      bar: {
        glyph: "attention",
        label: "Running, not confirmed ready",
        note: "Port 5173 did not answer within 60 seconds.",
      },
    },
  },
  "port-in-use": {
    terminal: BUN_DEV_ENDED,
    startsAgain: true,
    pane: {
      lines: BUN_LINES,
      bar: ended({
        glyph: "attention",
        label: "Did not start again",
        facts: undefined,
        note: "Port 5173 is in use by node (PID 48213).",
        action: serverAgain,
      }),
    },
  },
  "previous-process": {
    terminal: BUN_DEV_ENDED,
    startsAgain: true,
    pane: {
      lines: BUN_LINES,
      bar: ended({
        glyph: "attention",
        label: "Did not start again",
        facts: undefined,
        note: "The process from before the restart may still run (PID 47702). End it first.",
        action: serverAgain,
      }),
    },
  },
  "three-tries": {
    terminal: BUN_DEV_ENDED,
    startsAgain: true,
    pane: {
      lines: BUN_BROKEN,
      bar: ended({
        glyph: "failed",
        label: "Did not start again",
        facts: "Exit code 1",
        note: "CompozyOS tried 3 times.",
        action: serverAgain,
      }),
    },
  },
  "needs-approval": {
    terminal: BUN_DEV_ENDED,
    startsAgain: true,
    pane: {
      lines: BUN_LINES,
      bar: ended({
        glyph: "attention",
        label: "Needs your approval",
        facts: undefined,
        note: "The permissions of this session changed. Run again approves it.",
        action: serverAgain,
      }),
    },
  },
  secret: {
    terminal: STRIPE_ENDED,
    owner: REFUND.title,
    pane: {
      lines: STRIPE_LINES,
      bar: ended({
        note: "It can’t run again because the command had a secret in it.",
        facts: "Today at 15:02",
        action: undefined,
      }),
    },
  },
};

export default function EndedTerminalDraft({ state }: PrototypeProps) {
  const narrow = useMediaQuery("(max-width: 879.98px)");
  const scene = SCENES[state] ?? SCENES.saved!;
  const owner = scene.owner ?? COUPON.title;
  const { terminal } = scene;
  return (
    <DraftShell app="terminal" glyph={<SquareTerminal />} scope="storefront" title={terminal.title}>
      <TerminalHeader
        directory={{
          cwd: terminal.cwd,
          label: terminal.cwd.split("/").at(-1)!,
          onCopy: () => undefined,
        }}
        hostChrome
        narrow={narrow}
        onNewTerminal={() => undefined}
        onStop={terminal.state === "running" ? () => undefined : undefined}
        owner={
          owner
            ? {
                title: owner,
                onOpen: () => goToDraft("restart-continuity-04-session-after-restart", "continued"),
              }
            : undefined
        }
        statusExtra={scene.startsAgain ? <StartsAgainMark /> : undefined}
        terminal={terminal}
      />
      <EndedTerminalPane key={state} {...scene.pane} />
    </DraftShell>
  );
}
