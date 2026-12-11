import { storyWorkspaceIds, storyWorkspacePaths } from "@/storybook/fintech-scenario";
import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import type { PanelAction, PanelBlock, PanelTab } from "../types";

export const swarmId = "sw_pix05";
export const workspaceId = storyWorkspaceIds.product;
export const start = Date.parse("2026-12-11T13:00:00Z");
export const at = (minute: number) => start + minute * 60_000;
export const timestamp = (minute: number) => new Date(at(minute)).toISOString();
export const sessionId = (name: string) => `sess-pix-${name}`;

// One snapshot across the five tabs. The lead participates in Activity and usage but
// doesn't count towards working members or assignment completion (swarm/status.go).
export const participants = [
  { name: "lead", title: "Coordinate the Pix release", badge: "running", minute: 32, tokens: 8640 },
  {
    name: "routing",
    title: "Replay traffic on the Costa route",
    badge: "done",
    minute: 23,
    tokens: 7210,
  },
  {
    name: "ledger",
    title: "Reconcile duplicate callbacks",
    badge: "running",
    minute: 32,
    tokens: 10120,
  },
  {
    name: "checkout",
    title: "Move the Pix code above order details",
    badge: "done",
    minute: 19,
    tokens: 4630,
  },
  { name: "deploy", title: "Stage the 5% rollout", badge: "failed", minute: 28, tokens: 5320 },
  { name: "qa", title: "Verify a single debit per order", badge: "idle", minute: 30, tokens: 6910 },
  {
    name: "docs",
    title: "Document the rollback steps",
    badge: "running",
    minute: 32,
    tokens: 3120,
  },
] as const;

export type Participant = (typeof participants)[number];
export type MemberName = Participant["name"];

export function releaseSession(id: string): SessionPayload | undefined {
  const member = participants.find(entry => sessionId(entry.name) === id);
  if (!member) return undefined;
  return {
    ...primarySessionFixture,
    id,
    workspace_id: workspaceId,
    workspace_path: storyWorkspacePaths.product,
    name: member.name,
    agent_name: member.name === "lead" ? "general" : "swarm-member",
    runtime: sessionRuntimeWithModel("codex"),
    branch: branch(member.name),
    badge: member.badge,
    created_at: timestamp(0),
    updated_at: timestamp(member.minute),
  };
}

export function branch(name: MemberName) {
  return name === "lead" ? "release/pix" : `swarm/pix05/${name}`;
}

export function swarmAction(tool: string, label: string, name?: MemberName): PanelAction {
  return {
    id: [swarmId, tool, name].filter(Boolean).join("-"),
    tool: `ext__swarm__${tool}`,
    label,
    input: name ? { swarm_id: swarmId, name } : { swarm_id: swarmId },
  };
}

const limit = 80000;
const used = participants.reduce((sum, member) => sum + member.tokens, 0);
const finish = swarmAction("finish", "Finish swarm");
const limits = swarmAction("limits", "Save limits");

// Mirrors panel_header.go, including the two forms the header exposes in its menu.
export const releaseHeader: PanelBlock = {
  type: "header",
  id: swarmId,
  title: "Pix checkout rollout",
  subtitle: "Reopen 5% of traffic on Costa once every payment reconciles.",
  state: { word: "Working", tone: "neutral" },
  metrics: [
    { label: "Needs you", value: 1 },
    { label: "Working", value: 2 },
    { label: "Standing by", value: 3 },
    { label: "Finished", value: 2 },
  ],
  actions: [swarmAction("pause", "Pause swarm")],
  menu: [
    {
      ...swarmAction("stop", "Stop swarm"),
      confirm: {
        title: "Stop the swarm?",
        body: "Every member stops now. The swarm pauses. You can resume it.",
        action_label: "Stop swarm",
      },
    },
  ],
  blocks: [
    {
      type: "progress",
      label: `${used} of ${limit} tokens`,
      total: limit,
      segments: [{ value: used, label: "Used", tone: "neutral" }],
    },
    {
      type: "text",
      spans: [
        { type: "text", text: "Last activity " },
        { type: "time", text: timestamp(32) },
      ],
    },
    {
      type: "form",
      id: finish.id,
      title: finish.label,
      tone: "destructive",
      fields: [{ id: "summary", label: "Final summary", type: "text", required: true }],
      submit: {
        action: {
          ...finish,
          fields: ["summary"],
          tone: "destructive",
          confirm: {
            title: "Finish the swarm?",
            body: "Every member is retired. Messages and captures stay readable. Work that is not landed stays in its working copy.",
            action_label: finish.label,
          },
        },
      },
    },
    {
      type: "form",
      id: limits.id,
      title: "Limits",
      fields: [
        { id: "live_members", label: "Live members (1–64)", type: "number", default: 8 },
        { id: "spend_tokens", label: "Spend limit (tokens)", type: "number", default: limit },
        { id: "helpers", label: "Allow members to add helpers", type: "toggle", default: false },
      ],
      submit: { action: { ...limits, fields: ["live_members", "spend_tokens", "helpers"] } },
      blocks: [
        {
          type: "action",
          action: {
            ...limits,
            id: limits.id + "-remove-spend",
            label: "Remove spend limit",
            input: { ...limits.input, spend_tokens: null },
          },
        },
      ],
    },
  ],
};

function group(id: string, title: string, names: MemberName[]): PanelBlock {
  const members = participants.filter(member => names.includes(member.name));
  const completed = members.filter(member => member.badge === "done");
  const failed = members.filter(member => member.badge === "failed");
  const label = `${completed.length} of ${members.length} finished`;
  const rows = [...members.filter(member => member.badge !== "done"), ...completed].map(member => ({
    id: member.name,
    title: member.name,
    subtitle: member.title,
    session_id: sessionId(member.name),
    secondary_state: member.badge === "done" ? "Finished" : undefined,
  }));
  return {
    type: "section",
    id: "group-" + id,
    title,
    subtitle: label,
    blocks: [
      {
        type: "progress",
        label,
        total: rows.length,
        segments: [
          { label: "Finished", tone: "neutral", value: completed.length },
          { label: "Failed", tone: "destructive", value: failed.length },
        ],
      },
      { type: "list", groups: [{ title: "", count: rows.length, rows }] },
    ],
  };
}

// A failed turn needs the operator. QA waiting on ledger is a separate member dependency.
export const releaseOverview: PanelTab = {
  id: "overview",
  title: "Overview",
  badge: 1,
  blocks: [
    {
      type: "attention",
      id: "operator-attention",
      title: "Needs you",
      items: [
        {
          id: "failed-deploy",
          kind: "failed",
          author: "deploy",
          since: timestamp(28),
          text: "deploy failed. Review the session before restarting the turn.",
          spans: [{ type: "session", id: sessionId("deploy"), text: "Open deploy" }],
        },
      ],
    },
    {
      type: "list",
      id: "waiting-chain",
      groups: [
        {
          title: "Waiting on another member",
          count: 1,
          rows: [
            {
              id: "waiting-qa",
              title: "qa",
              subtitle: "waits on ledger",
              session_id: sessionId("qa"),
            },
          ],
        },
      ],
    },
    {
      type: "section",
      id: "assignments",
      title: "Assignments",
      blocks: [
        group("payments", "Payment integrity", ["routing", "ledger", "checkout"]),
        group("release", "Release checks", ["deploy", "qa", "docs"]),
      ],
    },
  ],
};
