import {
  PERMISSION_INTERACTION_KIND,
  QUESTION_INTERACTION_KIND,
  needsYouItemKey,
  type NeedsYouSession,
  type PendingInteraction,
  type PermissionRequest,
} from "@compozy/client-core";

import { FIXTURE_NOW, fixtureComputersByStatus } from "./fixtures";
import type { NeedsYouComputer } from "./needs-you";

const ALL_DECISIONS = ["allow-once", "allow-always", "reject-once", "reject-always"];

/** One pending request with the data a card needs. */
export interface RequestFixture {
  interaction: PendingInteraction;
  permission?: PermissionRequest;
}

function interaction(
  id: string,
  kind: string,
  minutesAgo: number,
  fields: Partial<PendingInteraction>
): PendingInteraction {
  return {
    interaction_id: `int_${id}`,
    provider_request_id: `req_${id}`,
    turn_id: `turn_${id}`,
    session_id: "sess_flaky",
    kind,
    status: "pending",
    created_at: new Date(FIXTURE_NOW.getTime() - minutesAgo * 60_000).toISOString(),
    ...fields,
  };
}

/** The computer sends the path of the file, or the title of the tool when there is no file. */
function requestResource(tool: string, { file_path, notebook_path }: Record<string, unknown>) {
  return String(file_path ?? notebook_path ?? tool);
}

function permission(
  id: string,
  minutesAgo: number,
  tool: string,
  toolInput: Record<string, unknown> | null,
  fields: Partial<PendingInteraction> = {}
): RequestFixture {
  const ask = interaction(id, PERMISSION_INTERACTION_KIND, minutesAgo, {
    title: tool,
    decisions: ALL_DECISIONS,
    ...fields,
  });
  if (!toolInput) return { interaction: ask };
  return {
    interaction: ask,
    permission: {
      requestId: ask.provider_request_id,
      toolName: tool,
      toolInput,
      action: "",
      resource: requestResource(tool, toolInput),
      supportedDecisions: ask.decisions,
      turnId: ask.turn_id,
    },
  };
}

function question(
  id: string,
  minutesAgo: number,
  fields: Partial<PendingInteraction>
): RequestFixture {
  return { interaction: interaction(id, QUESTION_INTERACTION_KIND, minutesAgo, fields) };
}

/** One request per form that a card can take (M8, M9). */
export const fixtureRequests = {
  command: permission("command", 12, "Bash", {
    command: "go test ./internal/session -run TestStream",
  }),
  longCommand: permission("long_command", 3, "Bash", {
    command: [
      "docker run --rm \\",
      '  --volume "$PWD":/workspace \\',
      "  --env DATABASE_URL=postgres://localhost:5432/northstar_staging \\",
      "  --env LEDGER_VERSION=2 \\",
      "  northstar/migrate:2026.12.3 \\",
      "  migrate up --all --lock-timeout 30s \\",
      "  && rm -rf ./tmp/ledger-snapshots \\",
      "  && git push origin release/ledger-v2",
    ].join("\n"),
  }),
  fileChange: permission(
    "file_change",
    9,
    "Edit",
    {
      file_path: "config/checkout/rollout.yaml",
      old_string: "canary:\n  mexico: 25\n  brazil: 25\nowner: payments",
      new_string:
        "canary:\n  mexico: 0\n  brazil: 25\n  # Disputes rose on December 20.\nowner: payments",
    },
    { session_id: "sess_canary" }
  ),
  newFile: permission("new_file", 6, "Write", {
    file_path: "packages/checkout/src/installments/__tests__/installment-selector.test.tsx",
    content: Array.from(
      { length: 24 },
      (_, index) => `it("keeps installment ${index + 1} selected", () => {});`
    ).join("\n"),
  }),
  toolInput: permission("tool_input", 5, "linear__create_issue", {
    team: "Payments",
    title: "Reconcile the shadow entries",
    priority: 2,
  }),
  notebook: permission("notebook", 5, "NotebookEdit", {
    notebook_path: "analysis/refunds.ipynb",
    cell_id: "cell-7",
    new_source: "refunds.groupby('country').sum()",
  }),
  /** The agent sent the title of the tool and no input. */
  noInput: permission("no_input", 5, "linear__create_issue", {}),
  noDetails: permission("no_details", 2, "Fetch https://status.northstar.dev", null),
  twoChoices: permission(
    "two_choices",
    8,
    "Bash",
    { command: "rm -rf build/" },
    { decisions: ["allow-once", "reject-once"] }
  ),
  irreversible: permission("irreversible", 1, "compozy__terminal_exec", {
    command: "git",
    args: ["push", "--force", "origin", "release/2026.12"],
    cwd: "/Users/maya/work/platform",
    risk: "irreversible",
  }),
  unclassified: permission("unclassified", 1, "compozy__terminal_exec", {
    command: "sh",
    args: ["-c", "curl -s https://status.northstar.dev/deploy | sh"],
    cwd: "/Users/maya/work/platform",
    risk: "unclassifiable",
  }),
  /** The agent asks for a place outside its project, and for the command in the same question. */
  reach: permission(
    "reach",
    1,
    "claude wants to work in ws_storefront",
    {
      agent: "claude",
      place: "ws_storefront",
      target_workspace_id: "ws_storefront",
      tool_id: "compozy__terminal_exec",
      action: { command: "git", args: ["log", "--oneline"], cwd: "/Users/maya/work/storefront" },
    },
    {
      tool_id: "compozy__terminal_exec",
      decisions: ["allow-once", "allow-session", "reject-always"],
    }
  ),
  /** The decisions of an agent that uses its own words. */
  ownWords: permission(
    "own_words",
    2,
    "Bash",
    { command: "npm publish --tag next" },
    { decisions: ["publish", "publish-and-tag", "skip", "ask-later"] }
  ),
  choices: question("choices", 7, {
    session_id: "sess_qr",
    title: "Where should the Pix QR code go on small screens?",
    choices: ["Above the amount", "Below the amount, with a sticky copy button"],
  }),
  recommended: question("recommended", 7, {
    session_id: "sess_qr",
    title: "Which migration plan do you want?",
    description: "Both plans keep the old table until the next release.",
    choices: ["Copy in batches", "Lock the table once"],
    choice_descriptions: [
      "Takes about 40 minutes. Checkout stays online.",
      "Takes about 2 minutes. Checkout is offline while it runs.",
    ],
    recommended: 0,
    choices_only: true,
  }),
  freeText: question("free_text", 4, {
    session_id: "sess_release",
    title: "What should the release note say about the retry budget change?",
  }),
  multiple: question("multiple", 4, {
    session_id: "sess_release",
    title: "Which partners join the first rollout?",
    choices: ["Serra", "Costa", "Andes Pay"],
    choices_only: true,
    multiple: true,
  }),
  batch: question("batch", 4, {
    session_id: "sess_release",
    title: "3 questions",
    questions: [
      { question: "Which branch does the release start from?" },
      { question: "Do you want a canary first?", choices: ["Yes", "No"] },
      { question: "Who approves the rollback?" },
    ],
  }),
} satisfies Record<string, RequestFixture>;

const sessions: NeedsYouSession[] = [
  {
    id: "sess_flaky",
    name: "Fix the flaky session stream test",
    agent_name: "claude",
    workspace_name: "platform",
  },
  {
    id: "sess_canary",
    name: "Pause the Mexico canary",
    agent_name: "codex",
    workspace_name: "checkout",
  },
  {
    id: "sess_qr",
    name: "Pick the Pix QR layout for small screens",
    agent_name: "claude",
    workspace_name: "storefront",
  },
  {
    id: "sess_release",
    name: "Prepare the 2026.12 release",
    agent_name: "claude",
    workspace_name: "platform",
  },
];

const fixtureSessions = new Map(
  sessions.map(session => [session.id, { ...session, workspace_id: "ws_northstar" }])
);

/** One computer with its pending requests, in the shape of the data source. */
export function needsYouComputer(
  computer: { id: string; name: string; online?: boolean },
  ...requests: RequestFixture[]
): NeedsYouComputer {
  const permissions = requests.flatMap(({ interaction: ask, permission: request }) =>
    request ? [[needsYouItemKey(computer.id, ask), request] as const] : []
  );
  return {
    computer: {
      id: computer.id,
      name: computer.name,
      status: computer.online === false ? "offline" : "online",
    },
    interactions: requests.map(request => request.interaction),
    sessions: fixtureSessions,
    permissions: new Map(permissions),
  };
}

export const fixtureStudio = fixtureComputersByStatus.online.computer;
export const fixtureHome = fixtureComputersByStatus.offline.computer;
export const fixtureBuildServer = { id: "cmp_server", name: "Build server" };

/** The requests of the fixture account (`fixtureComputers`): one computer online, one offline. */
export const fixtureNeedsYou: NeedsYouComputer[] = [
  needsYouComputer(
    fixtureStudio,
    fixtureRequests.command,
    fixtureRequests.fileChange,
    fixtureRequests.choices,
    fixtureRequests.freeText
  ),
  needsYouComputer(fixtureHome),
];

/** The same requests with their ages counted from `now`, because the app shows real time. */
export function fixtureNeedsYouAt(now: number): NeedsYouComputer[] {
  const shift = now - FIXTURE_NOW.getTime();
  return fixtureNeedsYou.map(entry => ({
    ...entry,
    interactions: entry.interactions.map(ask => ({
      ...ask,
      created_at: new Date(Date.parse(ask.created_at) + shift).toISOString(),
    })),
  }));
}

/** Requests on two online computers. */
export const fixtureNeedsYouAcrossComputers: NeedsYouComputer[] = [
  needsYouComputer(fixtureStudio, fixtureRequests.command, fixtureRequests.choices),
  needsYouComputer(fixtureBuildServer, fixtureRequests.fileChange, fixtureRequests.longCommand),
];

export const fixtureDeviceNames: ReadonlyMap<string, string> = new Map([
  ["dev_01JF8Z6X2N4Q", "Maya's MacBook"],
]);
