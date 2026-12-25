import { additionalSessions } from "./session-header-additional-fixtures";
import { continuedSessionFixture } from "@/systems/session/mocks/derive-fixtures";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { sessionOriginView } from "@/systems/session/lib/session-origin";
import { SESSION_LINK_SETS } from "@/systems/session/mocks/session-links-fixtures";
import { linkFacts } from "@/systems/session/lib/session-linked-work";
import type { WorktreeChipState } from "@/systems/workspace/components/worktree-state-chip";
import type { SessionStatusMove } from "@/systems/session/components/session-status-line";
import { COMPUTERS_PRO, LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";
import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";
import {
  pullRequestFacts,
  SESSION_PULL_REQUEST_CHIP_STATES,
} from "@/systems/session/mocks/session-pull-request-fixtures";
import type { SessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";

const studioComputer = COMPUTERS_PRO.find(c => c.name === "studio");
if (!studioComputer) throw new Error("The session header requires the studio computer fixture.");
export const studio = { ...studioComputer, name: "mac-studio" };

export const extensionPanels = {
  Swarm: {
    icon: "network",
    rows: ["Delivery receipts", "Reconnect tests", "Review checks"],
  },
  Checks: { icon: "activity", rows: ["9 checks passed", "5 checks pending"] },
  Spec: { icon: "list-checks", rows: ["Rules engine", "Dispatch", "Dashboard"] },
};

export type ExtensionPanelName = keyof typeof extensionPanels;

export interface Example extends RemoteSessionRowEntry {
  prompt: string;
  answer: string;
  source?: { id: string; kind: "fork" | "continue" | "switch"; unavailable?: boolean };
  move?: SessionStatusMove["phase"] | "moved";
  stream?: "connecting" | "catching-up" | "reconnecting" | "paused" | "disconnected";
  archived?: boolean;
  seenRequired?: boolean;
  unrestricted?: boolean;
  worktree?: WorktreeChipState;
  pullRequestState?: string;
  agentMode?: "active" | "paused";
  superseded?: boolean;
  sideChats?: ExampleMessage[][];
  stopContext?: { hasLiveGoal: boolean; runningProcesses: number; processPorts: number[] };
  userScope?: boolean;
  child?: boolean;
  panels?: { name: ExtensionPanelName; needsReview?: boolean; unavailable?: boolean }[];
}

const remote = {
  computerId: studio.id,
  computerName: studio.name,
  isLocal: false,
  iconKind: studio.iconKind,
  platform: studio.platform,
  project: "compozy",
  agent: "General",
  provider: "codex",
  model: "6.3 Astra xhigh",
  state: "running",
  column: "in_progress",
  minutesAgo: 1,
  updatedLabel: "1m",
} as const;
const local = {
  ...remote,
  computerId: "local",
  computerName: LOCAL_COMPUTER.name,
  isLocal: true,
  platform: LOCAL_COMPUTER.platform,
  iconKind: LOCAL_COMPUTER.iconKind,
  provider: "claude",
  model: "Opus 5.5 high",
} as const;

export function worktreeBlocked(row: Example) {
  return Boolean(row.worktree && row.worktree !== "discovered");
}

export const sessions: Example[] = [
  {
    ...remote,
    id: "swarm",
    title: "Swarm messaging reliability",
    prNumber: 2347,
    branch: "swarm-messaging-reliability",
    panels: [{ name: "Swarm" }, { name: "Checks" }],
    sideChats: [
      [{ id: "receipts", text: "Which receipts were duplicated?" }],
      [{ id: "retry", text: "What happens on a retry?" }],
    ],
    prompt:
      "Check delivery when a worker reconnects. Keep the pull request open while the checks run.",
    answer:
      "I reproduced the duplicate after a worker reconnected. The sender retried the message before it received the first receipt.\n\nI updated the delivery check in `daba265c5`. The retry now reuses the original message ID. Both workers received one copy.",
  },
  {
    ...remote,
    id: "forked",
    stopContext: { hasLiveGoal: true, runningProcesses: 1, processPorts: [4400] },
    title: "Retry delivery receipts",
    prNumber: 2347,
    branch: "swarm-messaging-reliability",
    source: { id: "swarm", kind: "fork" },
    panels: [
      { name: "Swarm", needsReview: true },
      { name: "Checks", unavailable: true },
    ],
    sideChats: [
      [{ id: "receipts", text: "Which receipts were duplicated?" }],
      [{ id: "retry", text: "What happens on a retry?" }],
    ],
    prompt: "Check whether replaying a receipt can duplicate the message.",
    answer:
      "Both workers received the same delivery ID. I replayed the receipt after reconnecting. The message appeared once in each inbox.",
  },
  {
    ...remote,
    id: "design",
    title: "Spec: Design Intelligence",
    project: "protohq-platform",
    prNumber: 94,
    branch: "feat/design-intelligence",
    panels: [{ name: "Spec" }],
    source: { id: "docs", kind: "switch" },
    agent: "Spec conductor",
    state: "idle",
    column: "in_review",
    provider: "claude",
    model: "Opus 5.5 high",
    minutesAgo: 3,
    updatedLabel: "3m",
    prompt: "Integrate the rules engine and tell me which parts still need review.",
    answer:
      "The rules engine is on `feat/design-intelligence`. All 166 tests passed.\n\nThe pull request merged without conflicts. The dispatch and dashboard changes still need review.",
  },
  {
    ...local,
    id: "copy",
    title: "Review session labels",
    state: "idle",
    column: "in_review",
    minutesAgo: 8,
    updatedLabel: "8m",
    prompt: "Check the labels in the session list.",
    answer: "The list and board use the same labels. Selecting a label now filters both views.",
  },
  {
    ...remote,
    id: "history",
    title: "Preserve pending messages when the active session changes computers during a reconnect",
    branch: "fix/preserve-pending-messages-on-reconnect",
    minutesAgo: 14,
    updatedLabel: "14m",
    prompt: "Check the queue during a move between computers.",
    answer:
      "I found a gap between the last receipt and the first retry. I am checking the queue after the move.",
  },
  {
    ...local,
    id: "docs",
    title: "Plan design rule integration",
    superseded: true,
    state: "done",
    column: "done",
    project: "protohq-platform",
    minutesAgo: 20,
    updatedLabel: "20m",
    prompt: "Split the rules engine work into phases.",
    answer:
      "The rules engine, dispatch and dashboard each need a separate review. I switched this session to Spec conductor.",
  },
  {
    ...local,
    id: "continued",
    title: "Check labels in Kanban",
    source: { id: "copy", kind: "continue" },
    agent: "Code engineer",
    branch: "fix/kanban-labels",
    minutesAgo: 5,
    updatedLabel: "5m",
    prompt: "Continue with the board. Keep the same label filters.",
    answer:
      "The three selected labels now filter the list and the board. I am checking the empty columns.",
  },
  {
    ...local,
    id: "linked",
    title: "Review release changes",
    state: "attention",
    column: "needs_you",
    minutesAgo: 6,
    updatedLabel: "6m",
    prompt: "Check the pull requests for this release.",
    answer:
      "The login redirect fix still has two failing checks. I grouped the pull requests by status so you can review the blockers first.",
  },
  {
    ...local,
    id: "handoff",
    title: "Move the build to mac-studio",
    move: "review",
    state: "attention",
    column: "needs_you",
    minutesAgo: 7,
    updatedLabel: "7m",
    prompt: "Move the build to mac-studio after this turn.",
    answer: "The destination has a different checkout. Review the target project before the move.",
  },
  {
    ...remote,
    id: "connection",
    title: "Fix the login redirect loop",
    prNumber: 951,
    branch: "fix/login-redirect",
    stream: "reconnecting",
    minutesAgo: 10,
    updatedLabel: "10m",
    prompt: "Check the failures after the login redirect change.",
    answer:
      "The redirect now returns to the correct page. The lint and web checks still need attention.",
  },
  {
    ...local,
    id: "missing",
    title: "Restore the test environment",
    branch: "qa/reconnect-smoke",
    worktree: "missing",
    unrestricted: true,
    state: "attention",
    column: "needs_you",
    minutesAgo: 11,
    updatedLabel: "11m",
    prompt: "Run the reconnect scenario in its worktree.",
    answer: "The worktree directory is missing. Choose a checkout before continuing.",
  },
  {
    ...local,
    id: "always",
    agent: "Triage Lead",
    title: "Triage Lead",
    agentMode: "active",
    seenRequired: true,
    state: "attention",
    column: "needs_you",
    minutesAgo: 12,
    updatedLabel: "12m",
    prompt: "Watch the issue queue for duplicates.",
    answer:
      "I found one duplicate in the reconnect reports. I linked both reports and left the original issue open.",
  },
  {
    ...remote,
    id: "user",
    project: "User",
    userScope: true,
    title: "Plan the next release",
    minutesAgo: 15,
    updatedLabel: "15m",
    prompt: "Collect the decisions for the next release.",
    answer:
      "The session header and review panel are ready for design review. I am checking the remaining decisions.",
  },
  {
    ...local,
    id: "archive",
    title: "Archive the rollout notes",
    archived: true,
    state: "done",
    column: "done",
    minutesAgo: 28,
    updatedLabel: "28m",
    prompt: "Summarize the completed rollout.",
    answer:
      "All four projects use the new session list. The migration report is in the release notes.",
  },
  {
    ...remote,
    id: "keys",
    title: "Refresh signing keys",
    project: "gateway",
    state: "done",
    column: "done",
    minutesAgo: 33,
    updatedLabel: "33m",
    prompt: "Verify the rotation date.",
    answer: "The new keys are active. The previous keys expire on Friday.",
  },
  {
    ...local,
    id: "search",
    title: "Filter archived sessions",
    state: "done",
    column: "done",
    minutesAgo: 48,
    updatedLabel: "48m",
    prompt: "Include archived sessions in search.",
    answer: "Search now includes archived sessions when you select Archived.",
  },
  ...additionalSessions.map((row, i): Example => ({
    ...local,
    ...row,
    state: row.move ? "running" : row.seenRequired ? "attention" : "idle",
    column: row.move ? "in_progress" : row.seenRequired ? "needs_you" : "in_review",
    minutesAgo: 60 + i * 10,
    updatedLabel: Math.floor((60 + i * 10) / 60) + "h",
    prompt: row.title + ".",
    branch: row.move ? undefined : "release/" + row.id,
    prNumber: SESSION_PULL_REQUEST_CHIP_STATES.find(item => item.id === row.pullRequestState)?.facts
      .pull_request
      ? 960 + i
      : undefined,
  })),
];

export function linkedWork(row: Example): SessionPullRequestFacts | null {
  const sample = SESSION_PULL_REQUEST_CHIP_STATES.find(item => item.id === row.pullRequestState);
  if (sample) {
    const pr = sample.facts.pull_request;
    return {
      ...sample.facts,
      branch: row.branch ?? "",
      pull_request: pr && row.prNumber ? { ...pr, number: row.prNumber, url: "" } : null,
    };
  }
  if (row.id === "connection") return linkFacts(SESSION_LINK_SETS.mixed[0]!);
  if (!row.prNumber)
    return row.branch && !worktreeBlocked(row)
      ? {
          branch: row.branch,
          pull_request: null,
          pull_request_lookup: {
            state: "ok",
            cause: "",
            stale: false,
            observed_at: "2026-12-18T02:06:00Z",
          },
        }
      : null;
  const merged = row.id === "design";
  return {
    ...pullRequestFacts({
      number: row.prNumber,
      url: row.prNumber === 2347 ? "https://github.com/compozy/compozy/pull/2347" : "",
      state: merged ? "merged" : "open",
      head_sha: merged ? "84009764" : "daba265c5",
      ...(merged
        ? {}
        : {
            checks: { state: "pending", passed: 9, failed: 0, pending: 5, failed_names: [] },
            review_decision: "none",
          }),
    }),
    pull_request_lookup: {
      state: "ok",
      cause: "",
      stale: false,
      observed_at: "2026-12-18T02:06:00Z",
    },
    branch: row.branch ?? "",
  };
}

export function initialSession(state: string) {
  const ids: Record<string, string> = {
    "a-open": "swarm",
    "a-actions": "forked",
    "a-merged": "design",
    "a-offline": "history",
    "a-local": "copy",
  };
  return ids[state] ?? state;
}

export function sessionSource(active: Example, all: Example[]) {
  if (!active.source) return null;
  const parent = all.find(item => item.id === active.source?.id);
  const kind = active.source.kind === "fork" ? "fork" : "continue";
  const child = continuedSessionFixture({
    ...primarySessionFixture,
    id: active.source.id,
    agent_name: parent?.agent.toLowerCase() ?? "general",
  });
  return sessionOriginView(
    {
      ...child,
      lineage: { ...child.lineage!, kind },
      derivation: { ...child.derivation!, kind, replace_source: active.source.kind === "switch" },
    },
    parent && !active.source.unavailable ? parent : null
  );
}

export type ExampleMessage = { id: string; text: string };
