import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import type { SpecChildSession, SpecCycleSnapshot } from "../model";
import { selectSpecCounts } from "./snapshots";
import { isoAgo } from "./time";

export const SPEC_CONDUCTOR_SESSION_ID = "sess-sc-conductor";

export interface ConductorTranscriptTurn {
  id: string;
  role: "user" | "agent";
  text: string;
}

const COMP_WORKSPACE = {
  workspace_id: "ws_compozy",
  workspace_path: "/Users/pedro/Dev/compozy/compozy",
} as const;

/** Derives the conductor's rail badge from the snapshot state and open attention count. */
export function conductorBadgeFor(snapshot: SpecCycleSnapshot): SessionPayload["badge"] {
  const counts = selectSpecCounts(snapshot);
  if (snapshot.state === "delivered") return "done";
  if (snapshot.state === "failed") return "needs-attention";
  if (counts.openAttention > 0) return "waiting-for-input";
  return "running";
}

export function buildConductorSessionPayload(snapshot: SpecCycleSnapshot): SessionPayload {
  return {
    ...primarySessionFixture,
    ...COMP_WORKSPACE,
    id: snapshot.conductorSessionId,
    name: snapshot.title,
    agent_name: "spec_conductor",
    runtime: sessionRuntimeWithModel("claude"),
    state: snapshot.state === "delivered" ? "stopped" : "active",
    badge: conductorBadgeFor(snapshot),
    pending_interactions: [],
    lineage: undefined,
    created_at: snapshot.startedAt,
    updated_at: snapshot.finishedAt ?? isoAgo(1),
  };
}

function childBadgeFor(state: SpecChildSession["state"]): SessionPayload["badge"] {
  switch (state) {
    case "needs_you":
      return "waiting-for-input";
    case "failed":
      return "needs-attention";
    case "done":
    case "stopped":
      return "done";
    case "waiting":
      return "idle";
    case "running":
      return "running";
  }
}

export function childToSessionPayload(
  child: SpecChildSession,
  snapshot: SpecCycleSnapshot
): SessionPayload {
  const slice = child.sliceId ? snapshot.slices.find(item => item.id === child.sliceId) : undefined;
  const displayName = slice
    ? `${slice.id}: ${slice.scope}`
    : child.role === "reviewer"
      ? child.name === "reviewer-security"
        ? "Security review"
        : child.name === "reviewer-correctness"
          ? "Correctness review"
          : `Review: ${child.name}`
      : child.name;
  return {
    ...primarySessionFixture,
    ...COMP_WORKSPACE,
    id: child.id,
    name: displayName,
    agent_name: child.role === "reviewer" ? "reviewer" : "code_implementer",
    runtime: sessionRuntimeWithModel(child.provider),
    state: child.state === "done" || child.state === "stopped" ? "stopped" : "active",
    badge: childBadgeFor(child.state),
    pending_interactions: [],
    lineage: {
      parent_session_id: snapshot.conductorSessionId,
      root_session_id: snapshot.conductorSessionId,
      spawn_depth: 1,
      spawn_role: "subagent",
      auto_stop_on_parent: true,
      notify_creator: true,
      spawn_budget: { max_children: 5, max_depth: 1, ttl_seconds: 0 },
      permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
    },
    created_at: child.startedAt,
    updated_at: child.updatedAt,
  };
}

export const SIBLING_RAIL_SESSIONS: readonly SessionPayload[] = [
  {
    ...primarySessionFixture,
    ...COMP_WORKSPACE,
    id: "sess-sibling-webhook",
    name: "Fix billing webhook retry jitter",
    agent_name: "general",
    runtime: sessionRuntimeWithModel("codex"),
    state: "active",
    badge: "idle",
    pending_interactions: [],
    lineage: undefined,
    created_at: isoAgo(180),
    updated_at: isoAgo(62),
  },
  {
    ...primarySessionFixture,
    ...COMP_WORKSPACE,
    id: "sess-sibling-tokens",
    name: "Audit signed URL expiry headers",
    agent_name: "general",
    runtime: sessionRuntimeWithModel("claude"),
    state: "active",
    badge: "idle",
    pending_interactions: [],
    lineage: undefined,
    created_at: isoAgo(310),
    updated_at: isoAgo(135),
  },
];

/** Builds a concise, truthful conductor transcript matching the active snapshot state. */
export function buildConductorTranscriptTurns(
  snapshot: SpecCycleSnapshot
): readonly ConductorTranscriptTurn[] {
  const counts = selectSpecCounts(snapshot);
  const userTurn: ConductorTranscriptTurn = {
    id: "turn-user",
    role: "user",
    text: `/spec-cycle ${snapshot.objective}`,
  };

  if (snapshot.state === "authoring") {
    return [
      userTurn,
      {
        id: "turn-agent",
        role: "agent",
        text: [
          `Drafting the spec for **${snapshot.title}** under \`.compozy/tasks/${snapshot.slug}/\`.`,
          "",
          "- Putting together the product spec, interface notes, and storage plan.",
          "- Writing the build plan next; nothing starts building until you approve it.",
        ].join("\n"),
      },
    ];
  }

  if (snapshot.state === "plan_waiting") {
    return [
      userTurn,
      {
        id: "turn-agent",
        role: "agent",
        text: [
          `The spec for **${snapshot.title}** is ready, and the build plan breaks it into **${counts.slicesTotal} parts** across backend (5), interface (3), and guide (1).`,
          "",
          "Reply here to accept the plan or ask for changes before building starts.",
        ].join("\n"),
      },
    ];
  }

  if (snapshot.state === "delivered") {
    return [
      userTurn,
      {
        id: "turn-agent",
        role: "agent",
        text:
          snapshot.finalSummary ??
          `All ${counts.slicesTotal} parts combined cleanly on \`${snapshot.integrationBranch}\` and shipped.`,
      },
    ];
  }

  if (snapshot.state === "delivering") {
    const { delivery } = snapshot;
    let body: string;
    if (delivery.checksFailed > 0 && delivery.prNumber) {
      const total = delivery.checksPassed + delivery.checksFailed + delivery.checksPending;
      body = `The web type check failed on PR #${delivery.prNumber} (${delivery.checksPassed} of ${total} checks passed). Sent it back to Export history for a fix; checks will re-run once the repair lands.`;
    } else if (snapshot.stateWord === "Ready to ship") {
      body = `Review cleared for **${snapshot.title}** across ${delivery.reviewRound || 2} rounds. All ${counts.slicesTotal} parts are verified on \`${snapshot.integrationBranch}\` and ready to open a pull request.`;
    } else if (snapshot.stateWord === "Waiting on checks" && delivery.prNumber) {
      body = `All ${delivery.checksPassed} checks passed on PR #${delivery.prNumber}. Waiting on automated review checks to finish.`;
    } else if (snapshot.stateWord === "Testing journeys" && delivery.prNumber) {
      body = `All ${delivery.checksPassed} checks passed on PR #${delivery.prNumber}. Verifying end-to-end journeys now (1 of 3 verified).`;
    } else if (snapshot.stateWord === "Ready to merge" && delivery.prNumber) {
      body = `PR #${delivery.prNumber} passed all ${delivery.checksPassed} checks, both review rounds, and all 3 journeys. Ready for you to merge, or reply here if you want changes first.`;
    } else if (snapshot.stateWord === "Ready to merge") {
      body = `All ${delivery.checksPassed} local checks and 3 product journeys passed on \`${snapshot.integrationBranch}\`. Ready for you to merge locally, or reply here if you want changes first.`;
    } else if (delivery.prNumber) {
      const total = delivery.checksPassed + delivery.checksFailed + delivery.checksPending;
      body = `Shipping **${snapshot.title}** via PR #${delivery.prNumber}. ${delivery.checksPassed} of ${total} checks passed (${delivery.checksPending} still running or queued).`;
    } else {
      body = `Preparing to ship **${snapshot.title}** on \`${snapshot.integrationBranch}\` (${counts.slicesIntegrated} of ${counts.slicesTotal} parts combined).`;
    }
    return [userTurn, { id: "turn-agent", role: "agent", text: body }];
  }

  const openAttention = snapshot.attention.filter(item => item.status !== "answered");

  if (snapshot.state === "review") {
    const lines = [
      `Reviewing **${snapshot.title}** on \`${snapshot.integrationBranch}\` (round ${snapshot.delivery.reviewRound || 1}, all ${counts.slicesTotal} parts combined).`,
      "",
    ];
    if (snapshot.delivery.openBlockers > 0) {
      lines.push(
        `Two reviewers flagged ${snapshot.delivery.openBlockers} must-fix issues. Sent them back to Download endpoints for a fix; round 2 will re-verify once the repair lands.`
      );
    } else {
      lines.push(`${counts.liveSessions} reviewers active checking the combined changes.`);
    }
    return [userTurn, { id: "turn-agent", role: "agent", text: lines.join("\n") }];
  }

  const sessionNote =
    snapshot.totalChildSessions && snapshot.totalChildSessions > counts.liveSessions
      ? `, ${counts.liveSessions} of ${snapshot.totalChildSessions} builders active`
      : "";
  const isConflict = snapshot.conductorNotice?.kind === "conflict";
  const headerLine =
    snapshot.state === "failed"
      ? `Work stopped on **${snapshot.title}** (${counts.slicesIntegrated} of ${counts.slicesTotal} parts combined on \`${snapshot.integrationBranch}\`).`
      : isConflict
        ? `Combining overlapping edits on \`${snapshot.integrationBranch}\` (${counts.slicesIntegrated} of ${counts.slicesTotal} parts combined).`
        : snapshot.state === "blocked"
          ? `Paused on **${snapshot.title}** (${counts.slicesIntegrated} of ${counts.slicesTotal} parts combined on \`${snapshot.integrationBranch}\`).`
          : `Building **${snapshot.title}** (${counts.slicesIntegrated} of ${counts.slicesTotal} parts combined on \`${snapshot.integrationBranch}\`${sessionNote}).`;

  const lines = [headerLine, ""];

  if (snapshot.state === "failed") {
    lines.push(
      "The background export queue reached its retry limit. Previously landed parts are untouched; reply here to guide the next step."
    );
  } else if (isConflict) {
    lines.push(
      "Combining HTTP export endpoints and Background export queue in the status polling routes, then running the export tests. No input is needed."
    );
  } else if (openAttention.length > 0) {
    lines.push(
      `Blocked on **${openAttention[0]!.title}**. Reply here to resolve this blocker and resume the remaining parts.`
    );
  } else if (snapshot.stateWord === "Fixing") {
    lines.push(
      `${counts.liveSessions} builders active. The background export queue is in a follow-up fix round after combining feedback.`
    );
  } else {
    lines.push(
      `${counts.liveSessions} builders active in parallel. Nothing needs your input right now.`
    );
  }

  return [userTurn, { id: "turn-agent", role: "agent", text: lines.join("\n") }];
}
