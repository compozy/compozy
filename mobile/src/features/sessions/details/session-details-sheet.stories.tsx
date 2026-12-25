import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";

import {
  fixtureLabelCatalog,
  fixtureSessionChanges,
  fixtureSessionUsage,
} from "@/data/fixture-session-details";
import { fixtureSessionSummary } from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import type { SessionUsage } from "@/data/session-actions";
import type { SessionSummary } from "@/data/sessions";
import { SheetFrame } from "@/gallery/screen-frames";

import { staleLabelOf } from "../list/session-list-model";
import { sessionMenu } from "../list/session-menu";
import { SessionDetailsSheet, type SessionDetailsSheetProps } from "./session-details-sheet";
import { sessionDetails } from "./session-details-model";
import { usageFacts } from "./session-usage";

const noop = () => undefined;
const COMPUTER = "Studio MacBook Pro";

const [URGENT, , , PAYMENTS, STOREFRONT, RELEASE] = fixtureLabelCatalog.labels;
const LABELS = [URGENT, PAYMENTS].flatMap(label => label ?? []);

type PullRequest = NonNullable<SessionSummary["pull_request"]>;

const pullRequest = (change: Partial<PullRequest> = {}): PullRequest => ({
  number: 412,
  url: "https://github.com/northstar/platform/pull/412",
  provider: "github",
  head_sha: "4f1c2aa",
  state: "open",
  draft: false,
  mergeable: "mergeable",
  ready_to_merge: false,
  review_decision: "review_required",
  checks: { state: "pending", passed: 11, failed: 0, failed_names: [], pending: 3 },
  ...change,
});

const FRESH = {
  state: "ok",
  stale: false,
  cause: "",
  observed_at: minutesAgo(1),
} as const satisfies SessionSummary["pull_request_lookup"];

const WORKING = fixtureSessionSummary({
  id: "ses_refund",
  name: "Ship the Mexico partial-refund fix",
  badge: "running",
  board_column: "working",
  turn_running: true,
  updated_at: minutesAgo(0),
  branch: "feat/mexico-partial-refunds",
  pull_request: pullRequest(),
  pull_request_lookup: FRESH,
  session_labels: LABELS,
  queue: { entries: 2, cap: 20 },
  monitor_summary: { active: 1 },
  process_summary: {
    supported: true,
    background: 1,
    terminals: 1,
    total: 4,
    trees: 2,
    ports: [3000, 5432],
  },
  subagent_summary: { total: 3, live: 2, attention: 0, failed: 0, most_urgent: "live" },
});

const child = (
  id: string,
  name: string,
  change: Partial<SessionSummary>,
  minutes: number
): SessionSummary =>
  fixtureSessionSummary({
    id,
    name,
    updated_at: minutesAgo(minutes),
    tree_parent_session_id: WORKING.id,
    ...change,
  });

const CHILDREN = [
  child("ses_child_1", "Write the refund ledger tests", { badge: "running" }, 1),
  child(
    "ses_child_2",
    "Check the partial-refund totals against the settlement export of the last quarter",
    { agent_name: "codex", provider: "codex", badge: "failed" },
    14
  ),
  child("ses_child_3", "Update the API reference", { badge: "done" }, 52),
];

interface StorySheetProps extends Pick<
  SessionDetailsSheetProps,
  "computerName" | "context" | "changes"
> {
  summary: SessionSummary;
  listed?: readonly SessionSummary[];
  live?: boolean;
  /** Null when the agent reported none. */
  usage: SessionUsage | null;
}

/** The sheet with the props that the details hook makes from one session. */
function StorySheet({ summary, listed = [], live = true, usage, ...props }: StorySheetProps) {
  const locale = useLocale();
  return (
    <SessionDetailsSheet
      {...props}
      details={sessionDetails({
        computerId: "cmp_studio",
        summary,
        listed,
        staleLabel: staleLabelOf(
          { computer: fixtureComputersByStatus.offline, live },
          FIXTURE_NOW,
          locale
        ),
        now: FIXTURE_NOW,
        locale,
      })}
      usage={usage ? usageFacts(usage, locale) : []}
      verbs={sessionMenu(summary, live, locale)}
      onAction={noop}
      onOpenRuntime={live ? noop : undefined}
      onOpenChanges={live ? noop : undefined}
      onStop={summary.turn_running ? noop : undefined}
      onCopyBranch={async () => true}
      onOpenLink={noop}
      onOpenSession={noop}
    />
  );
}

const meta = {
  title: "Screens/Session details",
  component: StorySheet,
  args: {
    summary: WORKING,
    listed: CHILDREN,
    computerName: COMPUTER,
    context: { used: 76_000, size: 200_000 },
    usage: fixtureSessionUsage,
    changes: fixtureSessionChanges.totals,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <SheetFrame>
        <Story />
      </SheetFrame>
    ),
  ],
} satisfies Meta<typeof StorySheet>;

export default meta;
type Story = StoryObj<typeof meta>;

/** A turn runs, so "Stop" stays in view under the facts. */
export const Working: Story = {};

/** The agent sent no usage and no context, and the session has no branch. */
export const FewFacts: Story = {
  args: {
    summary: fixtureSessionSummary({
      id: "ses_new",
      name: "Plan the settlement cutover",
      updated_at: minutesAgo(4),
    }),
    listed: [],
    context: null,
    usage: null,
    changes: null,
  },
};

export const Failed: Story = {
  args: {
    summary: fixtureSessionSummary({
      id: "ses_rollback",
      name: "Rollback drill for the 25% canary",
      badge: "failed",
      state: "stopped",
      updated_at: minutesAgo(71),
      branch: "chore/canary-rollback-drill",
      pull_request: pullRequest({
        checks: {
          state: "failing",
          passed: 11,
          failed: 2,
          failed_names: ["e2e", "lint"],
          pending: 0,
        },
      }),
      pull_request_lookup: FRESH,
      failure: {
        kind: "process",
        summary: "The agent stopped because its provider refused the account.",
      },
    }),
    listed: [],
    context: { used: 171_000, size: 200_000 },
  },
};

export const ReadyToMerge: Story = {
  args: {
    summary: fixtureSessionSummary({
      id: "ses_spei",
      name: "Fix the SPEI report totals",
      agent_name: "codex",
      provider: "codex",
      badge: "done",
      pinned_at: minutesAgo(300),
      updated_at: minutesAgo(24),
      branch: "fix/spei-report-totals",
      pull_request: pullRequest({
        ready_to_merge: true,
        review_decision: "approved",
        checks: { state: "passing", passed: 14, failed: 0, failed_names: [], pending: 0 },
      }),
      pull_request_lookup: FRESH,
    }),
    listed: [],
  },
};

export const InLater: Story = {
  args: {
    summary: fixtureSessionSummary({
      id: "ses_later",
      name: "Move the partner webhooks to v2",
      updated_at: minutesAgo(180),
      later: {
        parked_at: minutesAgo(120),
        pending_messages: 0,
        reason: "Waits on the new signing keys",
        return_at: minutesAgo(-60 * 40),
      },
    }),
    listed: [],
  },
};

/** Only the verbs that need no computer stay in the menu, so the sheet has no tiles. */
export const ComputerOffline: Story = {
  args: {
    summary: { ...WORKING, turn_running: false, badge: "idle" },
    listed: [],
    live: false,
    usage: null,
  },
};

export const LongNames: Story = {
  args: {
    summary: {
      ...WORKING,
      name: "Product images load slowly on the category page and shift the layout on small phones",
      branch: "perf/category-page-image-layout-shift-on-small-phones-2026-12",
      workspace_name: "partner-settlement-reconciliation-service-mexico",
      session_labels: [
        ...LABELS,
        ...[STOREFRONT, RELEASE].flatMap(label => label ?? []),
        { ...LABELS[0]!, id: "lbl_long", name: "Performance and layout stability" },
      ],
    },
    computerName: "Maya's very long MacBook Pro name in the Berlin office",
  },
};
