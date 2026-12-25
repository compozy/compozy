import { COMPUTERS_PRO } from "@/systems/computers/mocks/remote-computers-fixtures";
import { subagentFixture } from "../components/subagents/stories/subagent-story-fixtures";
import type { SubagentStatus } from "../components/subagents/types";
import type { SessionBoardColumnId } from "../lib/session-board-contract";
import type { SessionPayload } from "../types";
import { sessionFixtures, sessionRuntimeWithModel } from "./fixtures";
import { SESSIONS_BOARD_LATER } from "./sessions-board-fixtures";

export const machines = ["local", "omarchy"] as const;
export type Machine = (typeof machines)[number];
export type Owner = Machine | "local-personal" | "omarchy-personal";
export const computerName = (id: Machine) => (id === "local" ? "This computer" : "omarchy");
export const remote = { ...COMPUTERS_PRO[2]!, name: "omarchy", id: "omarchy" };

export interface Group {
  id: string;
  name: string;
  mode: "Single" | "Multiple";
}
export interface Label {
  id: string;
  name: string;
  color: string;
  group: string;
  archived?: boolean;
}
export interface Catalog {
  groups: Group[];
  labels: Label[];
}
export interface Entry {
  id: string;
  computer: Machine;
  parent?: string;
  roster?: SubagentStatus;
  pinned?: boolean;
  shelf: "active" | "archive" | "later";
  session: SessionPayload & { name: string; workspace_id: string };
  labels: string[];
  prompt: string;
  reply: string;
}

export const swatches = [
  "#A78BFA",
  "#F28396",
  "#EBA65C",
  "#68A6F2",
  "#49B7AA",
  "#C4A17B",
  "#A0ABBF",
  "#C88FDF",
];

function exampleCatalog(host: Machine, state: string): Catalog {
  const local = host === "local";
  if (local && ["first-label", "empty-catalog"].includes(state)) return { groups: [], labels: [] };
  const groups: Group[] = [
    { id: host + "-priority", name: "Priority", mode: "Single" },
    { id: host + "-area", name: "Area", mode: "Multiple" },
  ];
  function label(name: string, color: string, group = "", archived = false): Label {
    return {
      id: host + "-" + name.toLowerCase(),
      name,
      color,
      group: group ? host + "-" + group : "",
      archived,
    };
  }
  const urgent = label("Urgent", local ? swatches[1]! : swatches[7]!, "priority");
  const high = label("High", swatches[2]!, "priority");
  const labels = [
    ...(local
      ? [urgent, high, label("Normal", swatches[3]!, "priority")]
      : [high, urgent, label("Low", swatches[6]!, "priority")]),
    label("Web", swatches[4]!, "area"),
    label("API", swatches[0]!, "area"),
    label("Release", swatches[3]!),
    label("Launch week", swatches[5]!, "", true),
  ];
  if (local && state === "restore-conflict")
    labels.push({ ...label("Release", swatches[6]!, "", true), id: "former-release" });
  if (local && state === "archived-column")
    labels.push(label("Deferred", swatches[6]!, "priority", true));
  if (local && state === "volume")
    labels.push(label("Accessibility and internationalization", swatches[7]!, "area"));
  if (local && state === "capacity") {
    const domains = [
      "Accounts",
      "Billing",
      "Cloud",
      "Desktop",
      "Enterprise",
      "Forms",
      "Gateway",
      "Help",
      "Identity",
      "Jobs",
    ];
    for (const area of domains) {
      for (const part of [
        "Audit",
        "Docs",
        "Export",
        "Import",
        "Migration",
        "Mobile",
        "Onboarding",
        "Rollout",
        "Search",
        "Telemetry",
      ]) {
        if (labels.length < 101)
          labels.push(label(area + " · " + part, swatches[labels.length % swatches.length]!));
      }
    }
  }
  return { groups, labels };
}

export function catalogsFor(state: string): Record<Owner, Catalog> {
  return {
    local: exampleCatalog("local", state),
    omarchy: exampleCatalog("omarchy", state),
    "omarchy-personal": { groups: [], labels: [] },
    "local-personal": { groups: [], labels: [] },
  };
}

type Sample = [
  id: string,
  title: string,
  status: SessionBoardColumnId,
  labels: string[],
  prompt: string,
  reply: string,
  extra?: Partial<Pick<Entry, "computer" | "parent" | "shelf" | "roster">>,
];
const samples: Sample[] = [
  [
    "login",
    "Fix login",
    "working",
    ["urgent", "web", "api", "release"],
    "People get sent back to sign-in after they reset their password. Trace it through the form and the API.",
    "I found the redirect loop. The browser keeps the old session cookie after the password changes.\n\nThe reset endpoint already returns a fresh cookie. I’m updating the form to use it before it opens the dashboard, then checking what happens with two tabs open.",
  ],
  [
    "forms",
    "Audit forms",
    "needs_you",
    [],
    "Check the reset flow on desktop and mobile.",
    "The reset link opens the form in a new tab. Should the original tab sign in too?",
    { parent: "login" },
  ],
  [
    "tokens",
    "Check tokens",
    "working",
    [],
    "Check the cookie after a password reset.",
    "The first request still sends the old cookie. I’m following the redirect back to sign-in.",
    { parent: "forms" },
  ],
  [
    "safari",
    "Reproduce in Safari",
    "done",
    [],
    "Compare Safari and Firefox.",
    "Both browsers reproduce the redirect when the original tab stays open.",
    { parent: "login", roster: "completed" },
  ],
  [
    "docs",
    "Update docs",
    "done",
    ["normal", "web", "release"],
    "Document the new sign-in flow.",
    "The account guide now covers reset links, browser tabs and expired sessions.",
  ],
  [
    "expiry",
    "Verify token expiry",
    "needs_you",
    ["high", "api"],
    "Check the expiry window for password reset links.",
    "The server expires links after 15 minutes. The email still says 30 minutes. Should I change the email?",
  ],
  [
    "colors",
    "Check colors",
    "working",
    ["web"],
    "Look at the sign-in form in both themes.",
    "The focus ring is clear in dark mode. I’m checking the light theme on a phone.",
  ],
  [
    "cache",
    "Refresh signing keys",
    "in_review",
    ["high", "api"],
    "Check rotated keys on omarchy.",
    "The new keys are in place. The change is ready for review.",
    { computer: "omarchy" },
  ],
  [
    "redirect",
    "Trace mobile redirects",
    "working",
    ["urgent", "web", "release"],
    "Test redirects on a small screen.",
    "The reset page opens correctly. I’m checking the callback URL.",
    { computer: "omarchy" },
  ],
  [
    "mobile",
    "Inspect callback URLs",
    "waiting",
    [],
    "Trace the callback.",
    "Waiting for a new reset link.",
    { computer: "omarchy", parent: "redirect" },
  ],
  [
    "onboarding",
    "Trim onboarding copy",
    "done",
    ["low"],
    "Shorten the welcome message.",
    "I removed the second introduction and kept the setup instructions.",
    { computer: "omarchy" },
  ],
  [
    "sync",
    "Compare staging logs",
    "waiting",
    [],
    "Watch the staging deployment.",
    "Waiting for staging to come back online.",
    { computer: "omarchy" },
  ],
  [
    "archive",
    "Inspect old cookies",
    "done",
    [],
    "Review expired cookies.",
    "Expired cookies no longer reach the API.",
    { parent: "login", shelf: "archive" },
  ],
  [
    "guide",
    "Publish migration guide",
    "done",
    ["launch week"],
    "Prepare the migration guide.",
    "The migration guide is ready for the next release.",
    { shelf: "archive" },
  ],
  [
    "later",
    "Review recovery emails",
    "done",
    ["normal", "web"],
    "Check the email templates.",
    "The copy is ready for review.",
    { shelf: "later" },
  ],
];

export function labelSubagent({ id, parent, roster, session, reply }: Entry) {
  if (!roster || !parent) throw new Error("A delegated session needs a parent and a status.");
  const runtime = session.runtime.effective;
  return {
    ...subagentFixture({
      id: "sub-" + id,
      parent_session_id: parent,
      title: session.name,
      status: roster,
      error: roster === "failed" ? reply : null,
      runtime: {
        agent: session.agent_name,
        provider: runtime?.provider ?? "",
        model: runtime?.model ?? "",
        reasoning_effort: runtime?.reasoning_effort ?? "",
        speed: "",
      },
    }),
    child_session_id: id,
  };
}

export function sessionsFor(state: string): Entry[] {
  const rows = [...samples];
  if (state === "volume") {
    // Exercise both branch controls on the same root, as in the session list redesign.
    rows.push(
      [
        "links",
        "Check reset links",
        "working",
        [],
        "Check the expiry rules.",
        "I’m reviewing the expiry window.",
        { parent: "login" },
      ],
      [
        "cookies",
        "Compare cookies",
        "done",
        [],
        "Compare the two cookies.",
        "The cookies have different paths.",
        { parent: "login" },
      ],
      [
        "consent",
        "Check callback permissions",
        "needs_you",
        [],
        "Review callback access.",
        "I need approval to continue.",
        { parent: "login", roster: "waiting" },
      ],
      [
        "redirects",
        "Trace the redirect",
        "working",
        [],
        "Trace the redirect.",
        "I’m following the reset request.",
        { parent: "login", roster: "running" },
      ],
      [
        "retry",
        "Check the retry flow",
        "done",
        [],
        "Check the retry flow.",
        "The request timed out.",
        { parent: "login", roster: "failed" },
      ]
    );
    for (const area of [
      "Recovery",
      "Registration",
      "Checkout",
      "Invitations",
      "Profile",
      "Account deletion",
      "Passkeys",
      "Billing",
    ]) {
      for (const caseName of [
        "expired link",
        "resend email",
        "invalid code",
        "network disconnected",
      ]) {
        rows.push([
          area + "-" + caseName,
          area + " · " + caseName + " on a slow mobile connection",
          "in_review",
          ["urgent", "web", "accessibility and internationalization", "release"],
          "Review the " + area.toLowerCase() + " flow.",
          "The regression case is ready for review.",
        ]);
      }
    }
  }
  return rows.map(([id, name, status, labels, prompt, reply, extra], index) => {
    const computer = extra?.computer ?? "local";
    const project =
      extra?.parent === "login" || ["login", "tokens", "expiry", "docs"].includes(id)
        ? "compozy"
        : computer === "omarchy"
          ? "gateway"
          : "compozy-web";
    const agent = index % 3 === 1 ? "codex" : "claude";
    const shelf = extra?.shelf ?? "active";
    const updated = new Date(Date.now() - (index * 3 + 1) * 60000).toISOString();
    const activeLabels =
      computer === "local" && ["empty-catalog", "first-label"].includes(state)
        ? []
        : state === "archived-column" && id === "colors"
          ? ["deferred", "web"]
          : state === "bulk-failure" && id === "login"
            ? labels.map(l => (l === "urgent" ? "high" : l))
            : labels;
    const session: Entry["session"] = {
      ...sessionFixtures[1]!,
      id,
      name,
      computerId: computer,
      profile_name: "default",
      workspace_id: project,
      workspace_path: "~/Dev/" + project,
      agent_name: state === "volume" && id === "login" ? "orchestrator" : agent,
      runtime: sessionRuntimeWithModel(agent),
      board_column: status,
      pending_interactions: [],
      badge:
        status === "working"
          ? "running"
          : status === "needs_you"
            ? "waiting-for-input"
            : status === "waiting"
              ? "waiting"
              : "done",
      created_at: updated,
      updated_at: updated,
      archived_at: shelf === "archive" ? updated : null,
      later: shelf === "later" ? SESSIONS_BOARD_LATER[0]!.later : null,
    };
    if (extra?.roster === "failed") session.badge = "failed";
    if (state === "volume" && id === "docs") {
      session.runtime = {
        ...session.runtime,
        selected: sessionRuntimeWithModel("claude").effective,
        selection_revision: 2,
      };
    }
    if (state === "volume" && id === "expiry") session.effective_workspace_access = "unrestricted";
    return {
      id,
      computer,
      shelf,
      ...extra,
      labels: activeLabels.map(k => computer + "-" + k),
      session,
      prompt,
      reply,
      pinned:
        (state === "populated" || state === "pinned-family") && (id === "login" || id === "forms"),
    };
  });
}
