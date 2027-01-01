import type { Locale } from "@compozy/i18n";
import * as tools from "@compozy/i18n/messages/mobile_tools";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import type { TranscriptMessage, TranscriptMessagePart } from "@/data/sessions";
import { formatElapsed } from "@/lib/time";

import { markOfPart, type MarkedRows } from "./agent-messages";
import { compactionRow, eventOf, eventRow, type Steer, type TurnOutcome } from "./event-model";
import { countText, type CountMessages } from "./messages";
import { planSteps } from "./plan-model";
import { permissionReceipt } from "./receipt-model";
import { reportRow } from "./report-model";
import { SESSION_MESSAGE_PART } from "./session-message-model";
import { subagentOf, subagentsLabel } from "./subagent-model";
import { isInterrupted, toolCallView, type ToolCallView, type TurnPhase } from "./tool-call-model";
import { isToolPart } from "./tool-identity";
import type {
  FoldRow,
  PlanRow,
  SubagentView,
  ThoughtRow,
  ToolRow,
  TranscriptRow,
  TurnEndRow,
} from "./transcript-rows";
import { asRecord, instantOf, textOf } from "./values";
import { changedFiles, workSummary } from "./work-summary";

/** The messages of one turn of the agent, with what the rest of the transcript says about it. */
export interface Turn {
  id: string;
  messages: readonly TranscriptMessage[];
  live: boolean;
  outcome: TurnOutcome | null;
  /** A steer replaced the turn. */
  replaced: boolean;
  computerName: string;
  locale: Locale;
  steerShown(steer: Steer): boolean;
  /** The rows that the marks of the agent messages replace, by message ID. */
  marked: ReadonlyMap<string, MarkedRows>;
}

type WorkItem = ToolRow | ThoughtRow;

/** Calls that another row of the turn shows, by their ID. */
interface OwnedCalls {
  sent: ReadonlySet<string>;
  agents: ReadonlySet<string>;
}

const LIVE_CALLS: CountMessages = {
  one: tools.mobile_tools_group_live_one,
  other: tools.mobile_tools_group_live_other,
};

const partsOf = (turn: Turn) => turn.messages.flatMap(message => message.parts);

function ownedCalls(parts: readonly TranscriptMessagePart[]): OwnedCalls {
  const sent = new Set<string>();
  const agents = new Set<string>();
  for (const part of parts) {
    const id = textOf(asRecord(part.data).tool_call_id);
    if (!id) continue;
    if (part.type === SESSION_MESSAGE_PART) sent.add(id);
    if (part.type === "data-compozy-subagent") agents.add(id);
  }
  return { sent, agents };
}

/** Calls that a subagent made, by the call that started the subagent. */
function nestedCalls(
  parts: readonly TranscriptMessagePart[],
  phase: TurnPhase,
  locale: Locale
): Map<string, ToolCallView[]> {
  const nested = new Map<string, ToolCallView[]>();
  for (const part of parts) {
    const parent = part.parentToolCallId;
    if (!parent || !isToolPart(part)) continue;
    nested.set(parent, [...(nested.get(parent) ?? []), toolCallView(part, phase, locale)]);
  }
  return nested;
}

/** Collects the rows of a turn. Calls and thoughts in a row wait in `work`, so they can join. */
class TurnRows {
  readonly rows: TranscriptRow[] = [];
  readonly calls: ToolCallView[] = [];
  private work: WorkItem[] = [];
  private agents: { key: string; views: SubagentView[] } | null = null;

  constructor(private readonly locale: Locale) {}

  addWork(item: WorkItem) {
    this.closeAgents();
    if (item.kind === "tool") this.calls.push(item.tool);
    // A terminal that the agent opened for the user stays on its own line.
    if (item.kind === "tool" && item.tool.visibleTerminal) this.add(item);
    else this.work.push(item);
  }

  addAgent(key: string, view: SubagentView) {
    this.closeWork();
    if (this.agents) this.agents.views.push(view);
    else this.agents = { key, views: [view] };
  }

  add(row: TranscriptRow) {
    this.close();
    const last = this.rows.at(-1);
    if (row.kind === "notice" && last?.kind === "notice" && last.event === row.event) {
      this.rows[this.rows.length - 1] = { ...last, count: last.count + 1 };
      return;
    }
    this.rows.push(row);
  }

  close() {
    this.closeWork();
    this.closeAgents();
  }

  private closeAgents() {
    if (!this.agents) return;
    const { key, views } = this.agents;
    this.agents = null;
    const live = views.some(view => view.state === "working");
    const label = subagentsLabel(views, this.locale);
    this.rows.push({ kind: "subagents", key, label, live, agents: views });
  }

  private closeWork() {
    const items = this.work;
    this.work = [];
    const running = (item: WorkItem) =>
      item.kind === "tool" ? item.tool.state === "running" : item.active;
    this.pushWork(
      items.filter(item => !running(item)),
      false
    );
    this.pushWork(items.filter(running), true);
  }

  private pushWork(items: readonly WorkItem[], live: boolean) {
    const [first] = items;
    if (!first) return;
    if (items.length === 1) {
      this.rows.push(first);
      return;
    }
    const calls = items.flatMap(item => (item.kind === "tool" ? [item.tool] : []));
    const label = live
      ? countText(LIVE_CALLS, calls.length, this.locale)
      : workSummary(calls, items.length - calls.length, this.locale);
    const key = `work:${first.key}${live ? ":live" : ""}`;
    this.rows.push({ kind: "work", key, label, live, items });
  }
}

function buildRows(turn: Turn, phase: TurnPhase): TurnRows {
  const { locale } = turn;
  const parts = partsOf(turn);
  const owned = ownedCalls(parts);
  const nested = nestedCalls(parts, phase, locale);
  const approvals = approvalsByCall(parts, locale);
  const callParts = new Map(
    parts.filter(isToolPart).map(part => [part.toolCallId ?? "", part] as const)
  );
  const built = new TurnRows(locale);
  let plan: PlanRow | null = null;

  const addPart = (part: TranscriptMessagePart, key: string, last: boolean) => {
    const steps = planSteps(part);
    if (steps) {
      // An agent sends the whole plan again after each step. One card shows the newest.
      if (plan) plan.steps = steps;
      else built.add((plan = { kind: "plan", key, steps, live: turn.live }));
      return;
    }
    if (isToolPart(part)) {
      const id = part.toolCallId ?? "";
      if (owned.sent.has(id)) return;
      const call = toolCallView(part, phase, locale);
      if (owned.agents.has(id) && call.state !== "failed") return;
      // CompozyOS read its own files to prepare the turn. That is not the agent's work.
      if (call.internal && call.state === "done") return;
      const children = nested.get(id) ?? call.children;
      const approval = approvals.get(id) ?? null;
      const tool = children.length > 0 || approval ? { ...call, children, approval } : call;
      built.addWork({ kind: "tool", key, tool });
      return;
    }
    const row = dataRow(part, key, turn, callParts);
    if (row) {
      built.add(row);
      return;
    }
    const text = part.text?.trim();
    if (part.type === "text" && text) built.add({ kind: "text", key, text });
    if (part.type === "reasoning" && text) {
      built.addWork({ kind: "thought", key, text, active: phase === "live" && last });
    }
    if (part.type === "data-compozy-subagent") {
      const id = textOf(asRecord(part.data).tool_call_id) ?? "";
      const callPart = callParts.get(id);
      const call = callPart ? toolCallView(callPart, phase, locale) : null;
      if (call?.state !== "failed") {
        built.addAgent(key, subagentOf(part.data, call, nested.get(id) ?? [], locale));
      }
    }
  };

  const marks = new Set<string>();
  for (const message of turn.messages) {
    const marked = turn.marked.get(message.id);
    message.parts.forEach((part, index) => {
      // A subagent's own work stays behind the call that started it.
      if (part.parentToolCallId) return;
      const mark = markOfPart(marked, message.id, part, index);
      if (mark !== undefined) {
        // Hidden messages leave no gap, so the calls around them still join.
        if (mark && !marks.has(mark.key)) built.add(mark);
        if (mark) marks.add(mark.key);
        return;
      }
      const key = `${message.id}:${part.toolCallId || part.id || index}`;
      const last = message === turn.messages.at(-1) && index === message.parts.length - 1;
      addPart(part, part.type.startsWith("data-") ? `${key}:${part.type}` : key, last);
    });
  }
  built.close();
  return built;
}

function approvalsByCall(
  parts: readonly TranscriptMessagePart[],
  locale: Locale
): Map<string, string> {
  const known = new Set(parts.filter(isToolPart).map(part => part.toolCallId));
  const approvals = new Map<string, string>();
  for (const part of parts) {
    if (part.type !== "data-compozy-permission") continue;
    const receipt = permissionReceipt(part.data, locale);
    if (receipt?.allowed && receipt.toolCallId && known.has(receipt.toolCallId)) {
      approvals.set(receipt.toolCallId, receipt.short);
    }
  }
  return approvals;
}

/** The row of a data part. Null for the parts that the turn shows in another way. */
function dataRow(
  part: TranscriptMessagePart,
  key: string,
  turn: Turn,
  callParts: ReadonlyMap<string, TranscriptMessagePart>
): TranscriptRow | null {
  const { locale, computerName } = turn;
  switch (part.type) {
    case "data-compozy-event": {
      const event = eventOf(part);
      return event && eventRow(event, key, { computerName, locale }, turn.steerShown);
    }
    case "data-compozy-compaction":
      return compactionRow(part.data, key, locale);
    case "data-compozy-report":
      return reportRow(part.data, key, locale);
    case "data-compozy-permission": {
      const receipt = permissionReceipt(part.data, locale);
      if (!receipt) return null;
      // The call itself says who allowed it. A rule that allowed another call is not news.
      const onCall = receipt.toolCallId !== null && callParts.has(receipt.toolCallId);
      if (receipt.allowed && (onCall || receipt.automatic)) return null;
      return { ...receipt.row, key };
    }
    case "data-compozy-component": {
      const card = asRecord(part.data);
      const title = textOf(card.title);
      // A card of the agent is a code fence in its answer. A card of a tool needs the computer.
      if (!title || card.origin === "agent") return null;
      const place = m.mobile_transcript_use_card_on({ computer: computerName }, { locale });
      const text = `${title}\n${place}`;
      return { kind: "notice", key, tone: "info", text, count: 1, event: `card:${key}` };
    }
    default:
      return null;
  }
}

/** Every instant that the computer recorded for the turn, for "Worked for 2m 14s". */
function turnInstants(turn: Turn): number[] {
  const instants = partsOf(turn).flatMap(part => {
    const at = instantOf(asRecord(part).timestamp) ?? instantOf(asRecord(part.data).timestamp);
    return at === null ? [] : [at];
  });
  return turn.outcome?.endedAt == null ? instants : [...instants, turn.outcome.endedAt];
}

function turnDuration(instants: readonly number[], locale: Locale): string | null {
  if (instants.length < 2) return null;
  const length =
    instants.reduce((a, b) => Math.max(a, b)) - instants.reduce((a, b) => Math.min(a, b));
  return formatElapsed(Math.max(1_000, length), locale);
}

/** Rows that a finished turn never hides: what the agent said, and what the user must know. */
function staysVisible(row: TranscriptRow): boolean {
  switch (row.kind) {
    case "work":
    case "thought":
    case "plan":
      return false;
    case "tool":
      return row.tool.visibleTerminal;
    case "subagents":
      return row.live;
    case "notice":
      return row.tone !== "info";
    default:
      return true;
  }
}

/** Inside a fold, the line of the fold already sums up the calls, so each one has its own line. */
function foldBody(rows: readonly TranscriptRow[]): TranscriptRow[] {
  return rows.flatMap((row): readonly TranscriptRow[] =>
    row.kind === "work" && row.items.every(item => item.kind === "tool") ? row.items : [row]
  );
}

function foldLead({ replaced, locale }: Turn, duration: string | null): string {
  if (duration) {
    const after = replaced ? m.mobile_transcript_replaced_after : m.mobile_transcript_worked_for;
    return after({ duration }, { locale });
  }
  return (replaced ? m.mobile_transcript_replaced : m.mobile_transcript_worked)({}, { locale });
}

function foldLabel(turn: Turn, duration: string | null, calls: readonly ToolCallView[]): string {
  const lead = foldLead(turn, duration);
  const counts = workSummary(calls, 0, turn.locale);
  return counts ? `${lead} · ${counts}` : lead;
}

const callsOf = (rows: readonly TranscriptRow[]) =>
  rows.flatMap(row => {
    if (row.kind === "tool") return [row.tool];
    if (row.kind !== "work") return [];
    return row.items.flatMap(item => (item.kind === "tool" ? [item.tool] : []));
  });

/** Puts the work of a finished turn behind one line, and keeps its answer below the line. */
function foldWork(
  turn: Turn,
  rows: readonly TranscriptRow[],
  duration: string | null
): readonly TranscriptRow[] {
  const answered = rows.at(-1)?.kind === "text";
  if (!turn.replaced && (rows.length < 2 || !answered)) return rows;
  const hidden = rows.filter(row => !staysVisible(row));
  const [first] = hidden;
  if (!first) return rows;
  const label = foldLabel(turn, duration, callsOf(hidden));
  const key = `fold:${turn.id}:${first.key}`;
  const fold: FoldRow = { kind: "fold", key, label, rows: foldBody(hidden) };
  return rows.flatMap(row => (row === first ? [fold] : staysVisible(row) ? [row] : []));
}

function endRow(turn: Turn, failed: boolean, duration: string | null): TurnEndRow {
  const row = { kind: "turn-end", key: `end:${turn.id}` } as const;
  const options = { locale: turn.locale };
  if (failed) {
    const text = duration
      ? m.mobile_transcript_failed_after({ duration }, options)
      : m.mobile_transcript_failed({}, options);
    return { ...row, tone: "destructive", text };
  }
  if (turn.outcome?.kind === "session-stopped") {
    const text = duration
      ? m.mobile_transcript_session_stopped_after({ duration }, options)
      : m.mobile_transcript_session_stopped({}, options);
    return { ...row, tone: "warning", text };
  }
  const text = duration
    ? m.mobile_transcript_you_stopped_after({ duration }, options)
    : m.mobile_transcript_you_stopped({}, options);
  return { ...row, tone: "warning", text };
}

/** The transcript shows a steer or a quota wait itself, so such a turn gets no line about its end. */
const endsQuietly = ({ replaced, outcome }: Turn) => replaced || outcome?.kind === "quota-wait";

/** The rows of one turn, oldest first. */
export function turnRows(turn: Turn): TranscriptRow[] {
  const interrupted = partsOf(turn).some(
    part => !part.parentToolCallId && isInterrupted(part.state)
  );
  const stopped = Boolean(turn.outcome) || interrupted;
  const phase: TurnPhase = turn.live ? "live" : stopped || turn.replaced ? "stopped" : "settled";
  const built = buildRows(turn, phase);
  if (turn.live) return built.rows;

  const instants = turnInstants(turn);
  const duration = turnDuration(instants, turn.locale);
  const failed =
    turn.outcome?.kind === "failed" ||
    built.rows.some(
      row => row.kind === "notice" && row.tone === "error" && row.event.startsWith("error:")
    );
  const ended = failed || (stopped && !endsQuietly(turn));
  const rows = ended ? [...built.rows] : [...foldWork(turn, built.rows, duration)];
  // The error itself says that the turn failed, so only a turn with work says for how long.
  if (ended && (!failed || built.calls.length > 0)) rows.push(endRow(turn, failed, duration));

  const files = changedFiles(built.calls);
  if (files.length > 0) rows.push({ kind: "changes", key: `changes:${turn.id}`, files });
  const answer = built.rows.findLast(row => row.kind === "text");
  if (answer?.kind === "text") {
    const sentAt = instants.length > 0 ? instants.reduce((a, b) => Math.max(a, b)) : null;
    rows.push({ kind: "actions", key: `actions:${answer.key}`, text: answer.text, sentAt });
  }
  return rows;
}
