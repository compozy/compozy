import type { PanelAction, PanelBlock, PanelRow, PanelTab } from "../types";
import { composer, messages } from "./swarm-activity";
import {
  branch,
  type MemberName,
  type Participant,
  participants,
  sessionId,
  swarmAction,
} from "./swarm-release";

function memberActions({ name, badge }: Participant) {
  const actions: PanelAction[] = [];
  if (badge === "running")
    actions.push({
      ...swarmAction("stop_member", "Stop turn", name),
      confirm: {
        title: `Stop ${name}'s turn?`,
        body: `${name} stops what it is doing and stands by. It stays in the swarm.`,
        action_label: "Stop turn",
      },
    });
  actions.push({
    ...swarmAction("retire", "Retire", name),
    tone: "destructive",
    confirm: {
      title: `Retire ${name}?`,
      body: `${name} stops and leaves the swarm. Its session stays in your history and its name stays taken.`,
      action_label: "Retire",
    },
  });
  return actions;
}

function memberRow(member: Participant): PanelRow {
  const { name, title, tokens } = member;
  const lead = name === "lead";
  const latest = messages.map(message => message.author).lastIndexOf(name);
  const line = messages[latest]?.spans
    .map(span => (span.type === "mention" ? "@" + span.name : span.text))
    .join("");
  const brief = participants.indexOf(member);
  const detail: PanelBlock[] = [
    {
      type: "text",
      spans: [
        ...(lead
          ? []
          : [
              { type: "tab", id: "messages", ref: String(brief), text: "Brief #" + brief },
              { type: "text", text: " · " },
            ]),
        { type: "code", text: branch(name) },
      ],
    },
    { type: "text", text: tokens + " tokens" },
  ];
  if (line)
    detail.push({
      type: "section",
      title: "Last messages",
      blocks: [
        {
          type: "text",
          spans: [
            { type: "tab", id: "messages", ref: String(latest + 1), text: "#" + (latest + 1) },
            { type: "text", text: ` ${name} · ${line}` },
          ],
        },
      ],
    });
  detail.push(composer(name));
  if (!lead) {
    const action = swarmAction("set_runtime", "Save model", name);
    detail.push({
      type: "form",
      id: action.id,
      title: "Change model",
      fields: [
        {
          id: "runtime",
          label: "Model",
          type: "runtime",
          required: true,
          default: { provider: "codex", model: "gpt-5", reasoning_effort: "medium" },
        },
      ],
      submit: { action: { ...action, fields: ["runtime"] } },
    });
  }
  return {
    id: name,
    title: name,
    session_id: sessionId(name),
    subtitle: [lead ? "" : title, line].filter(Boolean).join(" · "),
    secondary_state: name === "qa" ? "Waiting on ledger" : undefined,
    actions: lead ? undefined : memberActions(member),
    detail,
  };
}

function rosterGroup(title: string, names: MemberName[]) {
  const rows = participants
    .filter(p => names.includes(p.name))
    .map(memberRow)
    .sort((a, b) => a.title.localeCompare(b.title));
  return { title, rows, count: rows.length };
}

export const releaseMembers: PanelTab = {
  id: "members",
  title: "Members",
  blocks: [
    {
      type: "list",
      id: "swarm-members",
      roster: true,
      groups: [
        rosterGroup("Lead", ["lead"]),
        rosterGroup("Failed", ["deploy"]),
        rosterGroup("Working", ["ledger", "docs"]),
        rosterGroup("Waiting", ["qa"]),
        rosterGroup("Standing by", ["routing", "checkout"]),
      ],
    },
  ],
};
