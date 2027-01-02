import type {
  SubagentCodeReturnView,
  SubagentComputerView,
  SubagentFileReturnView,
  SubagentView,
} from "../types";
import { cardStates, secondsAgo, subagentFixture } from "./subagent-story-fixtures";

const STUDIO: SubagentComputerView = {
  id: "cmp_studio",
  name: "studio",
  session_id: "sess-studio",
  workspace_id: "ws-studio",
  connection: "connected",
  start: "confirmed",
  stop_requested: false,
  waiting_for: null,
  account_label: "Team plan",
  last_contact_at: secondsAgo(4),
  absent: null,
};

interface RemoteFixture extends Partial<SubagentView> {
  elapsed?: number;
  on?: Partial<SubagentComputerView>;
}

const remote = ({ on, ...row }: RemoteFixture): SubagentView =>
  subagentFixture({
    child_session_id: null,
    isolation: "worktree",
    placement: {
      reason: "local_full",
      message: "This computer is at its automatic limit (4 of 4 agents).",
    },
    ...row,
    computer: { ...STUDIO, ...on },
  });

const CODE: SubagentCodeReturnView = {
  state: "returned",
  ref: "refs/compozy/subagents/sub_01jz8q4t",
  commits: 2,
  changed_files: [
    "internal/billing/retry.go",
    "internal/billing/retry_test.go",
    "docs/billing/retries.md",
  ],
  changed_files_total: 3,
  uncommitted_files: 0,
  merge: "clean",
  expires_at: null,
};

const FILES: SubagentFileReturnView = {
  state: "returned",
  path: "~/.compozy/subagent-files/sub_01jz8q4t",
  files: ["reports/retry-audit.md", "reports/timings.csv"],
  files_total: 2,
  bytes: 48_640,
  skipped: [],
  expires_at: null,
};

const DAY_SECONDS = 24 * 60 * 60;
const nextWeek = secondsAgo(-6 * DAY_SECONDS);

/** One row for each state that only a subagent on another computer has. */
export const remoteStates = {
  sending: remote({
    id: "remote-sending",
    status: "queued",
    title: "Measure cold start of the importer",
    on: { start: "pending", session_id: null, workspace_id: null },
  }),
  unconfirmed: remote({
    id: "remote-unconfirmed",
    status: "queued",
    title: "Check the release checksums",
    on: { start: "unknown", session_id: null, workspace_id: null },
  }),
  queued: remote({
    id: "remote-queued",
    status: "queued",
    title: "Profile the ledger writes",
    on: { waiting_for: "slot" },
  }),
  working: remote({
    id: "remote-working",
    title: "Run the full browser suite",
    elapsed: 312,
  }),
  needsYou: remote({
    id: "remote-needs-you",
    status: "waiting",
    title: "Update the payment fixtures",
    elapsed: 98,
    on: { waiting_for: "approval" },
  }),
  waitingOnSubagents: remote({
    id: "remote-waiting-on-subagents",
    status: "waiting",
    title: "Split the refund audit",
    elapsed: 204,
    on: { waiting_for: "subagents" },
  }),
  offline: remote({
    id: "remote-offline",
    title: "Trace failed captures",
    elapsed: 940,
    on: { connection: "offline", last_contact_at: secondsAgo(260) },
  }),
  stoppingOffline: remote({
    id: "remote-stopping-offline",
    title: "Backfill the audit rows",
    elapsed: 1_210,
    on: { connection: "offline", stop_requested: true, last_contact_at: secondsAgo(260) },
  }),
  stopping: remote({
    id: "remote-stopping",
    title: "Verify currency rounding",
    elapsed: 77,
    on: { stop_requested: true },
  }),
  returning: remote({
    id: "remote-returning",
    title: "Draft the migration plan",
    elapsed: 405,
    code_return: { ...CODE, state: "pending", ref: null, changed_files: [] },
  }),
  removed: remote({
    id: "remote-removed",
    status: "interrupted",
    title: "Compare the two importers",
    elapsed: 640,
    on: { connection: "removed", session_id: null, workspace_id: null },
  }),
  clean: remote({
    id: "remote-clean",
    status: "completed",
    title: "Add billing retries",
    elapsed: 567,
    result_preview: "Retries use the budget of the job. The report lists each call.",
    code_return: CODE,
    file_return: FILES,
  }),
  conflicts: remote({
    id: "remote-conflicts",
    status: "completed",
    title: "Extract the billing client",
    elapsed: 731,
    result_preview: "The client has its own package.",
    on: {
      absent: {
        skills: ["release-notes"],
        skills_total: 1,
        mcp_servers: ["issue-tracker"],
        mcp_servers_total: 1,
      },
    },
    code_return: {
      ...CODE,
      merge: "conflicts",
      uncommitted_files: 3,
      changed_files: [
        "internal/billing/client/client.go",
        "internal/billing/client/client_test.go",
        "internal/billing/client/options.go",
        "internal/billing/invoice.go",
        "internal/billing/refund.go",
        "internal/billing/webhook.go",
        "internal/orders/summary.go",
      ],
      changed_files_total: 14,
    },
    file_return: {
      ...FILES,
      skipped: [
        { path: ".env.local", reason: "credential" },
        { path: "reports/latest", reason: "link" },
      ],
    },
  }),
  failedReturn: remote({
    id: "remote-failed-return",
    status: "completed",
    title: "Record the checkout timings",
    elapsed: 388,
    result_preview: "The timings are in the report.",
    code_return: { ...CODE, state: "no_commits", ref: null, commits: 0, changed_files: [] },
    file_return: {
      ...FILES,
      state: "failed",
      path: null,
      files: [],
      files_total: 0,
      bytes: 0,
      expires_at: nextWeek,
    },
  }),
} satisfies Record<string, SubagentView>;

/** A subagent on this computer that returned listed files. */
export const localWithFiles = subagentFixture({
  id: "local-files",
  status: "completed",
  title: "Write the retry report",
  isolation: "worktree",
  elapsed: 120,
  result_preview: "The report is ready.",
  file_return: FILES,
});

export const MIXED_ROSTER: SubagentView[] = [
  cardStates.runningProgress,
  remoteStates.working,
  remoteStates.needsYou,
  remoteStates.queued,
];

export const ALL_REMOTE_STATES: SubagentView[] = Object.values(remoteStates);
