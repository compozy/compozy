import type { PanelAction, PanelBlock, PanelRow, PanelTab } from "../types";
import { composer, messages, messageText, reports } from "./swarm-activity";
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
      ...swarmAction("stop_member", "Stop the turn", name),
      confirm: {
        title: `Stop ${name}'s turn?`,
        body: `${name} stops what it is doing and stands by. It stays in the swarm.`,
        action_label: "Stop the turn",
      },
    });
  actions.push({
    ...swarmAction("retire", "Remove from the swarm", name),
    tone: "destructive",
    confirm: {
      title: `Remove ${name} from the swarm?`,
      body: `${name} stops and leaves the swarm. Its session stays in your history and its name stays taken.`,
      action_label: "Remove from the swarm",
    },
  });
  return actions;
}

function memberRow(member: Participant, selected?: MemberName): PanelRow {
  const { name, title, tokens } = member;
  const lead = name === "lead";
  const recent = messages
    .flatMap((message, index) =>
      message.author === name ? [{ number: index + 1, line: messageText(message) }] : []
    )
    .reverse()
    .slice(0, selected === name ? 5 : 1);
  const report = reports.get(name);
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
  if (recent.length)
    detail.push({
      type: "section",
      title: "Last messages",
      blocks: recent.map(({ number, line }) => ({
        type: "text",
        spans: [
          { type: "tab", id: "messages", ref: String(number), text: "#" + number },
          { type: "text", text: ` ${name} · ${line}` },
        ],
      })),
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
    subtitle: [lead ? "" : title, recent[0]?.line].filter(Boolean).join(" · "),
    secondary_state: report ? "Waiting on " + report.targets.join(", ") : undefined,
    actions: lead ? undefined : memberActions(member),
    detail,
  };
}

export function releaseMembers(selected?: MemberName): PanelTab {
  function rosterGroup(title: string, names: MemberName[]) {
    const rows = participants
      .filter(p => names.includes(p.name))
      .map(member => memberRow(member, selected))
      .sort((a, b) => a.title.localeCompare(b.title));
    return { title, rows, count: rows.length };
  }

  return {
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
}
