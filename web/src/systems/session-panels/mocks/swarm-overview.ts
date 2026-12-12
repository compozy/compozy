import type { PanelBlock, PanelSpan, PanelTab } from "../types";
import { messageText, reports } from "./swarm-activity";
import { type MemberName, participants, sessionId, timestamp } from "./swarm-release";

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

// The producer resolves the current roster and computes circular membership before publishing.
const waitingRows = participants.flatMap(({ name }) => {
  const report = reports.get(name);
  if (!report) return [];
  const { targets, number, message } = report;
  const detail: PanelBlock[] = [
    waitNames("wait-targets-" + name, "Waiting on ", targets),
    {
      type: "text",
      id: "wait-report-" + name,
      spans: [
        { type: "tab", id: "messages", ref: String(number), text: "#" + number },
        { type: "text", text: " " + messageText(message) },
      ],
    },
    { type: "text", id: "wait-time-" + name, text: timestamp(message.minute) },
  ];
  if (name === "qa" || name === "ledger") {
    detail.push(waitNames("wait-cycle-" + name, "Circular reports involving ", ["ledger", "qa"]));
  }
  return [
    {
      id: "waiting-" + name,
      title: name,
      subtitle: "waits on " + targets.join(", "),
      session_id: sessionId(name),
      detail,
    },
  ];
});

function waitNames(id: string, label: string, names: string[]): PanelBlock {
  const spans: PanelSpan[] = [{ type: "text", text: label }];
  for (const name of names) {
    if (spans.length > 1) spans.push({ type: "text", text: ", " });
    spans.push({ type: "mention", name });
  }
  return { type: "text", id, spans };
}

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
          count: waitingRows.length,
          rows: waitingRows,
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
