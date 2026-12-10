import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { sessionMovedTargetName, sessionMoveStatusPhase } from "../../lib/session-move-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import {
  computerMoveFixture,
  MOVE_CAPTURE,
  MOVE_DEVBOX_COMPUTER,
  MOVE_MACBOOK,
  MOVE_STUDIO_COMPUTER,
  MOVE_WRITERS,
} from "../../mocks/session-move-fixtures";
import type { ComputerMovePayload, SessionPayload } from "../../types";
import { SessionMoveArrivalDetail, SessionMoveArrivalNotice } from "../session-move-arrival-notice";
import { SessionMoveDivider } from "../session-move-divider";
import { SessionStatusLine } from "../session-status-line";

const meta: Meta<typeof SessionMoveDivider> = {
  title: "systems/session/components/SessionMoveDivider",
  component: SessionMoveDivider,
  parameters: {
    docs: {
      description: {
        component:
          "The transcript boundary of a move (`_uiux.md` S4), the arrival facts under it on the target, and the status line words of a move that has not finished (S3) or finished (S8).",
      },
    },
  },
  args: { from: MOVE_MACBOOK, to: MOVE_DEVBOX_COMPUTER, onOpen: fn() },
  decorators: [
    Story => (
      <div className="flex max-w-3xl flex-col gap-4 p-8 text-fg">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Both computers are reachable: each name opens that copy. */
export const BothReachable: Story = {};

/** The other side is offline: its name is plain text. */
export const OtherSideOffline: Story = { args: { reachable: { from: false, to: true } } };

/** The move committed; the target has not started the session yet. */
export const Waiting: Story = { args: { state: "waiting" } };

/** The move aborted after the divider was written. */
export const Failed: Story = { args: { state: "failed" } };

/** What moved and what stopped, on the lead words' hover card. */
export const WithDetail: Story = {
  args: {
    detailOpen: true,
    detail: (
      <SessionMoveArrivalDetail
        capture={MOVE_CAPTURE}
        durationLabel="4.7 s"
        from={MOVE_MACBOOK}
        onOpenSource={fn()}
        source="MacBook"
        stopped={MOVE_WRITERS}
        to={MOVE_DEVBOX_COMPUTER}
        whenLabel="22:41"
      />
    ),
  },
};

/** A chain: each hop keeps its own divider in the copied history. */
export const Chain: Story = {
  render: args => (
    <>
      <SessionMoveDivider {...args} from={MOVE_MACBOOK} to={MOVE_DEVBOX_COMPUTER} />
      <SessionMoveDivider {...args} from={MOVE_DEVBOX_COMPUTER} to={MOVE_STUDIO_COMPUTER} />
    </>
  ),
};

/** On the target: the divider, then the facts the agent was told on arrival. */
export const ArrivalNotice: Story = {
  render: args => (
    <>
      <SessionMoveDivider {...args} />
      <SessionMoveArrivalNotice
        capture={MOVE_CAPTURE}
        cwd="/home/pedro/code/storefront"
        lines={[
          {
            kind: "derived-branch",
            branch: "fix/checkout-flake",
            derived: "fix/checkout-flake-moved-3f9a",
          },
          { kind: "runtime-fallback", model: "claude-opus-5-5", fallback: "claude-sonnet-5-5" },
          { kind: "pull-request", label: "PR #412", watched: true },
          { kind: "monitors-cancelled", names: ["deploy watch"] },
        ]}
        source="MacBook"
        target="devbox"
      />
    </>
  ),
};

/** The project setup failed on the target; the session still works. */
export const ArrivalSetupFailed: Story = {
  render: args => (
    <>
      <SessionMoveDivider {...args} />
      <SessionMoveArrivalNotice
        capture={MOVE_CAPTURE}
        cwd="/home/pedro/code/storefront"
        lines={[{ kind: "setup-failed", error: "npm ci exited with code 1." }]}
        source="MacBook"
        target="devbox"
      />
    </>
  ),
};

const session: SessionPayload = {
  ...primarySessionFixture,
  type: "user",
  lineage: undefined,
  archived_at: null,
};

function StatusFor({ move }: { move: ComputerMovePayload }) {
  const phase = sessionMoveStatusPhase(move);
  const movedTo = sessionMovedTargetName(move);
  return (
    <SessionStatusLine
      move={phase ? { phase, targetName: move.target.computer_name, onAction: fn() } : null}
      movedTo={movedTo}
      session={movedTo ? { ...session, archived_at: "2026-12-08T21:30:12Z" } : session}
    />
  );
}

/**
 * The status line through one move, read from `computer_move`: waits for the turn, needs a
 * review when the writers changed, moves, waits for devbox, and reads "Moved to devbox" on the
 * archived copy.
 */
export const StatusLine: Story = {
  render: () => (
    <>
      <StatusFor move={computerMoveFixture({ phase: "pending", pending_reason: "turn" })} />
      <StatusFor
        move={computerMoveFixture({ phase: "pending", pending_reason: "writers_changed" })}
      />
      <StatusFor move={computerMoveFixture({ phase: "exporting" })} />
      <StatusFor move={computerMoveFixture({ phase: "committed" })} />
      <StatusFor move={computerMoveFixture({ phase: "moved" })} />
    </>
  ),
};
