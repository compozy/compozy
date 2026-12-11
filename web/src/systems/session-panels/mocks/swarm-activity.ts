import type { PanelBlock, PanelEdge, PanelItem, PanelSpan, PanelTab } from "../types";
import {
  at,
  type MemberName,
  participants,
  sessionId,
  swarmAction,
  swarmId,
  timestamp,
} from "./swarm-release";

type Message = {
  author: MemberName;
  minute: number;
  kind: "note" | "brief" | "blocked" | "done" | "error";
  spans: PanelSpan[];
};

const mention = (name: MemberName): PanelSpan => ({ type: "mention", name });
const cite = (ref: number): PanelSpan => ({ type: "cite", ref: String(ref), text: "#" + ref });
const text = (body: string): PanelSpan => ({ type: "text", text: body });

// Numbering is shared by the feed, timeline markers, brief links and Progress captures.
export const messages: Message[] = [
  ...participants.slice(1).map((member, index): Message => ({
    author: "lead",
    minute: 1 + index,
    kind: "brief",
    spans: [text(member.title + ".")],
  })),
  {
    author: "checkout",
    minute: 7,
    kind: "note",
    spans: [text("The order summary pushes the Pix code below the fold on mobile.")],
  },
  {
    author: "routing",
    minute: 8,
    kind: "note",
    spans: [mention("lead"), text(" Serra crossed the timeout limit. Costa stayed below 1%.")],
  },
  {
    author: "lead",
    minute: 9,
    kind: "note",
    spans: [
      mention("routing"),
      text(" Replay Costa alone. "),
      mention("deploy"),
      text(" Keep Serra at zero."),
    ],
  },
  {
    author: "ledger",
    minute: 11,
    kind: "note",
    spans: [
      mention("qa"),
      text(" Three callbacks produced duplicate rows. Each bank receipt shows one debit."),
    ],
  },
  {
    author: "qa",
    minute: 12,
    kind: "note",
    spans: [
      mention("ledger"),
      text(" I can reproduce "),
      cite(10),
      text(" with the same callback ID."),
    ],
  },
  {
    author: "docs",
    minute: 15,
    kind: "note",
    spans: [mention("routing"), text(" Send the timeout threshold for the rollback guide.")],
  },
  {
    author: "checkout",
    minute: 19,
    kind: "done",
    spans: [
      text("Moved Copy Pix code above order details. "),
      mention("qa"),
      text(" Compare with "),
      cite(7),
      text("."),
    ],
  },
  {
    author: "routing",
    minute: 23,
    kind: "done",
    spans: [
      mention("docs"),
      text(" Stop at 1%. Costa stayed below that in all four windows. "),
      mention("lead"),
      text(" Replay attached."),
    ],
  },
  {
    author: "lead",
    minute: 24,
    kind: "note",
    spans: [
      mention("deploy"),
      text(" Stage Costa at 5% without opening traffic. Wait for "),
      mention("qa"),
      text(" to clear the ledger."),
    ],
  },
  {
    author: "deploy",
    minute: 27,
    kind: "blocked",
    spans: [
      mention("qa"),
      text(" Hold the rollout in "),
      cite(15),
      text(" until sign-off. Staging also hit a deployment lock."),
    ],
  },
  {
    author: "docs",
    minute: 29,
    kind: "blocked",
    spans: [
      mention("ledger"),
      text(" I need the recovery steps for "),
      cite(10),
      text(" before I can publish the rollback guide from "),
      cite(14),
      text("."),
    ],
  },
  {
    author: "qa",
    minute: 30,
    kind: "blocked",
    spans: [
      mention("ledger"),
      text(" I need the corrected journal for the three retries in "),
      cite(10),
      text(". Please include the callback ID from "),
      cite(11),
      text("."),
    ],
  },
  {
    author: "ledger",
    minute: 31,
    kind: "blocked",
    spans: [
      mention("qa"),
      text(" Two orders reconcile. I need the last receipt to finish the journal for "),
      cite(18),
      text("."),
    ],
  },
  {
    author: "lead",
    minute: 32,
    kind: "note",
    spans: [
      mention("docs"),
      text(" Include the lock recovery steps from "),
      cite(16),
      text(". Keep traffic closed until we resolve "),
      cite(19),
      text("."),
    ],
  },
];

export function messageText(message: Message) {
  return message.spans
    .map(span => (span.type === "mention" ? "@" + span.name : span.text))
    .join("");
}

export const reports = new Map<
  MemberName,
  { message: Message; number: number; targets: string[] }
>();
messages.forEach((message, index) => {
  if (message.kind !== "blocked") return;
  const targets = explicitMentions(message);
  reports.set(message.author, { message, number: index + 1, targets });
});

const items: PanelItem[] = messages.map(({ author, kind, minute, spans }, index) => ({
  number: index + 1,
  key: String(index + 1),
  author,
  kind,
  time: timestamp(minute),
  spans,
}));

export function composer(target?: MemberName): PanelBlock {
  const action = swarmAction("post", "Send");
  const id = target ? action.id + "-" + target : action.id;
  return {
    type: "composer",
    id,
    placeholder: "Write a message",
    submit: { field: "text", action: { ...action, id, fields: ["text"] } },
    ...(target
      ? { title: "Message " + target, text: "@" + target + " " }
      : { mentions: ["all", ...participants.map(p => p.name), "payments", "release"] }),
  };
}

export function completeWindow(total: number) {
  return { first: 1, last: total, total, has_earlier: false };
}

export const releaseMessages: PanelTab = {
  id: "messages",
  title: "Messages",
  badge: 3,
  blocks: [
    {
      type: "feed",
      id: "swarm-messages",
      items,
      window: completeWindow(items.length),
      search: true,
      rail: true,
      unread_from: items.length - 2,
      text: "No messages yet",
      hint: "Members post here once they start.",
      filters: [
        ...[...participants.map(p => p.name), "operator"].map(label => ({
          id: "member:" + label,
          label,
        })),
        { id: "kind:brief", label: "Briefs" },
        { id: "kind:note", label: "Notes" },
        { id: "kind:blocked", label: "Blocked" },
        { id: "kind:done", label: "Done" },
        { id: "kind:error", label: "Errors" },
        { id: "kind:system", label: "System" },
        { id: "mentions_me", label: "Mentions me" },
      ],
    },
    composer(),
  ],
};

function turn(
  lane: MemberName,
  from: number,
  to: number,
  tone: "working" | "done" | "failed" = "done"
): PanelSpan {
  return { id: `turn-${lane}-${from}`, lane, from: at(from), to: at(to), tone };
}

const spans = [
  turn("lead", 0, 6),
  turn("routing", 1, 8),
  turn("ledger", 2, 11),
  turn("checkout", 3, 19),
  turn("deploy", 4, 10),
  turn("qa", 5, 12),
  turn("docs", 6, 15),
  turn("lead", 8, 10),
  turn("routing", 9, 23),
  turn("ledger", 12, 21),
  turn("qa", 19, 24),
  turn("docs", 23, 32, "working"),
  turn("lead", 23, 25),
  turn("deploy", 24, 28, "failed"),
  turn("qa", 25, 30),
  turn("lead", 27, 32, "working"),
  turn("ledger", 30, 32, "working"),
];
const marks = messages.map(({ author, minute }, index) => ({
  lane: author,
  at: at(minute),
  ref: String(index + 1),
}));
const nodes = participants.map(({ name }) => ({
  id: name,
  title: name,
  session_id: sessionId(name),
}));

// The activity graph counts stored recipients, including the implicit lead on reports.
// The wait map above uses only the explicit mentions in the blocked message.
function explicitMentions(message: Message) {
  return message.spans.flatMap(span => (span.type === "mention" && span.name ? [span.name] : []));
}

function recipients(message: Message) {
  const names = new Set(explicitMentions(message));
  if (message.author !== "lead" && ["done", "blocked", "error"].includes(message.kind))
    names.add("lead");
  return names;
}

function mentionEdges(): PanelEdge[] {
  const byPair = new Map<string, PanelEdge>();
  for (const message of messages) {
    for (const name of recipients(message)) {
      const key = message.author + ":" + name;
      const weight = (byPair.get(key)?.weight ?? 0) + 1;
      byPair.set(key, { from: message.author, to: name, weight });
    }
  }
  return [...byPair.values()].sort(
    (left, right) => left.from.localeCompare(right.from) || left.to.localeCompare(right.to)
  );
}
const edges = mentionEdges();

export interface GraphFocus {
  block: string;
  node?: MemberName;
  edge?: { from: MemberName; to: MemberName };
}

// The graph's focused feed uses the original message numbers, including gaps.
// Match panel_activity_sheet.go and the node/edge predicates in panel_message_store.go.
function graphMessages(focus?: GraphFocus): PanelBlock[] {
  const from = focus?.node ?? focus?.edge?.from;
  const to = focus?.edge?.to;
  if (!from) return [];
  const matches = items.filter((item, index) => {
    const source = messages[index];
    const mentioned = source && recipients(source).has(to ?? from);
    return to ? item.author === from && mentioned : item.author === from || mentioned;
  });
  return [
    {
      type: "feed",
      id: "activity-messages",
      title: to ? `Messages where ${from} mentioned ${to}` : `Messages involving ${from}`,
      text: "No messages recorded in the current replay window.",
      spans: [
        mention(from),
        ...(to ? [mention(to)] : []),
        { type: "tab", id: "messages", text: "Messages" },
      ],
      items: matches,
      window: {
        first: matches[0]?.number ?? 0,
        last: matches.at(-1)?.number ?? 0,
        total: matches.length,
        has_earlier: false,
      },
    },
  ];
}

export function releaseActivity(focus?: GraphFocus): PanelTab {
  return {
    id: "activity",
    title: "Activity",
    blocks: [
      {
        type: "tabs",
        id: "activity-views-" + swarmId,
        label: "Activity view",
        tabs: [
          {
            id: "lanes",
            title: "Lanes",
            blocks: [
              {
                type: "timeline",
                id: "activity-lanes",
                replay: true,
                range: { from: at(0), to: at(32) },
                lanes: nodes,
                spans,
                marks,
                window: completeWindow(spans.length + marks.length),
              },
            ],
          },
          {
            id: "graph",
            title: "Graph",
            blocks: [
              {
                type: "graph",
                id: "activity-graph",
                table_label: "Who mentioned whom",
                text: "Nobody has mentioned anyone yet.",
                nodes,
                edges,
                window: completeWindow(edges.length),
                blocks: graphMessages(focus),
              },
            ],
          },
        ],
      },
    ],
  };
}
