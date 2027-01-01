import type { Locale } from "@compozy/i18n";

import { fixtureAgentSession } from "@/data/fixture-always-on";
import { fixtureSessionSummary } from "@/data/fixture-sessions";
import { FIXTURE_NOW, minutesAgo } from "@/data/fixtures";
import type { SessionUsage } from "@/data/session-actions";
import type { SessionSummary } from "@/data/sessions";

import { pullRequestStatus } from "../pull-request-status";
import { forkSource, formatTokens, sessionDetails } from "../session-details-model";
import { usageContext, usageFacts } from "../session-usage";

type PullRequest = NonNullable<SessionSummary["pull_request"]>;

const READY: PullRequest = {
  number: 412,
  url: "https://github.com/northstar/platform/pull/412",
  provider: "github",
  head_sha: "4f1c2aa",
  state: "open",
  draft: false,
  mergeable: "mergeable",
  ready_to_merge: true,
  review_decision: "approved",
  checks: { state: "passing", passed: 14, failed: 0, failed_names: [], pending: 0 },
};

const lookup = (stale: boolean): SessionSummary["pull_request_lookup"] => ({
  state: "ok",
  stale,
  cause: "",
  observed_at: minutesAgo(1),
});

describe("pullRequestStatus", () => {
  it("Should name the fact that blocks the merge first", () => {
    const failing: PullRequest = {
      ...READY,
      ready_to_merge: false,
      review_decision: "changes_requested",
      checks: { state: "failing", passed: 11, failed: 2, failed_names: [], pending: 1 },
    };
    expect(pullRequestStatus(failing, lookup(false), "en")).toEqual({
      label: "2 of 14 checks failing",
      tone: "destructive",
    });
    expect(pullRequestStatus(READY, lookup(false), "en")).toEqual({
      label: "Ready to merge",
      tone: "success",
    });
  });

  it("Should never say that an old lookup is ready to merge", () => {
    for (const old of [lookup(true), null]) {
      expect(pullRequestStatus(READY, old, "en")).toEqual({ label: "Checks pass", tone: "muted" });
    }
  });
});

describe("sessionDetails", () => {
  const read = (
    summary: SessionSummary,
    listed: readonly SessionSummary[] = [],
    locale: Locale = "en"
  ) => sessionDetails({ computerId: "cmp_studio", summary, listed, now: FIXTURE_NOW, locale });
  const session = (id: string, change: Partial<SessionSummary> = {}) =>
    fixtureSessionSummary({ id, name: id, updated_at: minutesAgo(5), ...change });
  const lineage = (kind: "spawn" | "fork") =>
    ({ kind, parent_session_id: "open" }) as SessionSummary["lineage"];

  it("Should show an always-on session as its agent, with the title of the session below", () => {
    const main = fixtureAgentSession(
      { id: "ses_gate", agent_name: "merge-gate", name: "Run the daily command" },
      { pending_proposals_count: 2 }
    );
    expect(read(main)).toMatchObject({
      title: "Merge Gate",
      subtitle: "Run the daily command",
      signal: { glyph: "attention", label: "2 need you" },
    });
    // The read of one session has no summary of the agent, but it names the agent.
    expect(read({ ...main, instance_summary: undefined }).title).toBe("Merge Gate");
  });

  it("Should leave out each fact that the computer did not send", () => {
    expect(read(session("open"))).toMatchObject({
      branch: null,
      pullRequest: null,
      parent: null,
      labels: [],
      activity: [],
      children: [],
      moreChildren: 0,
    });
  });

  it("Should list the children, without the forks, and count the ones that are not loaded", () => {
    const open = session("open", {
      children: { total: 3, done: 1, in_review: 0, needs_you: 0, waiting: 0, working: 2 },
    });
    const details = read(open, [
      open,
      session("spawned", { name: "Write the docs", lineage: lineage("spawn"), badge: "failed" }),
      session("forked", { lineage: lineage("fork") }),
      session("other"),
    ]);
    expect(details.children.map(({ title, detail }) => [title, detail])).toEqual([
      ["Write the docs", "Failed"],
    ]);
    expect(details.moreChildren).toBe(2);
  });

  it("Should name the source of a fork, which is not its parent", () => {
    const summary = session("copy", { lineage: lineage("fork"), parent_title: "Replay analysis" });
    expect(read(summary).parent).toBeNull();
    expect(forkSource({ computerId: "cmp_studio", summary, listed: [], locale: "en" })).toEqual({
      ref: { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "open" },
      title: "Replay analysis",
    });
    const child = session("child", { lineage: lineage("spawn"), parent_title: "Replay analysis" });
    expect(
      forkSource({ computerId: "cmp_studio", summary: child, listed: [], locale: "en" })
    ).toBeNull();
  });

  it("Should take the labels of a top session from its list row, without the archived ones", () => {
    const label = { color: "#2f9e68", group_id: null, name_key: "", position: 0 };
    const listed = session("open", {
      session_labels: [
        { ...label, id: "a", name: "Payments", archived: false },
        { ...label, id: "b", name: "Old", archived: true },
      ],
    });
    expect(read(session("open"), [listed]).labels.map(({ name }) => name)).toEqual(["Payments"]);
    const child = session("open", { lineage: lineage("spawn") });
    expect(read(child, [listed]).labels).toEqual([]);
  });

  it("Should say that the computer does not answer, and not the last known state", () => {
    const details = sessionDetails({
      computerId: "cmp_studio",
      summary: session("open", { badge: "failed" }),
      listed: [],
      staleLabel: "Offline · last seen 42 min ago",
      now: FIXTURE_NOW,
      locale: "en",
    });
    expect(details).toMatchObject({
      signal: { label: "Offline · last seen 42 min ago", glyph: "idle", needsYou: false },
    });
  });

  it("Should say what works now", () => {
    const open = session("open", {
      subagent_summary: { total: 6, live: 2, attention: 1, failed: 3, most_urgent: "attention" },
      process_summary: {
        supported: true,
        background: 1,
        terminals: 1,
        total: 4,
        ports: [3000, 5432],
      },
      queue: { entries: 2, cap: 20 },
    });
    const values = (locale: Locale) =>
      read(open, [], locale).activity.map(({ id, value }) => [id, value]);
    expect(values("en")).toEqual([
      ["queue", "2"],
      ["subagents", "2 working · 1 needs you · 3 failed"],
      ["processes", "2 running · ports 3000, 5432"],
    ]);
    expect(values("pt-BR")).toEqual([
      ["queue", "2"],
      ["subagents", "2 trabalhando · 1 precisa de você · 3 falharam"],
      ["processes", "2 em execução · portas 3000, 5432"],
    ]);
  });

  it("Should name what a waiting session waits for", () => {
    const waiting = (waiting_on: SessionSummary["waiting_on"], locale: Locale = "en") =>
      read(session("open", { badge: "waiting", waiting_on }), [], locale).activity.find(
        ({ id }) => id === "waiting"
      )?.value;
    expect(waiting("sessions")).toBe("Sessions");
    expect(waiting("monitor")).toBe("A monitor");
    expect(waiting("provider_quota")).toBe("Provider quota");
    expect(waiting("provider_quota", "pt-BR")).toBe("Cota do provedor");
  });
});

describe("session usage", () => {
  const usage = (change: Partial<SessionUsage> = {}): SessionUsage => ({
    turn_count: 9,
    total_tokens: 1_284_310,
    total_cost: 4.176,
    cost_currency: "USD",
    cost_status: "actual",
    context: { state: "reported", used: 76_000, size: 200_000 },
    ...change,
  });
  const cost = (change: Partial<SessionUsage>) =>
    usageFacts(usage(change), "en").find(({ id }) => id === "cost")?.value;

  it("Should mark an estimate, and never show an amount that the computer does not know", () => {
    expect(cost({})).toBe("$4.18");
    expect(cost({ cost_status: "estimated" })).toBe("≈ $4.18");
    expect(cost({ cost_status: "included" })).toBe("Included");
    expect(cost({ cost_status: "unknown", total_cost: 0 })).toBe("Unavailable");
    expect(cost({ cost_status: undefined })).toBeUndefined();
    const silent = usage({ cost_status: undefined, total_tokens: null, turn_count: 0 });
    expect(usageFacts(silent, "en")).toEqual([]);
  });

  it("Should ignore an old or missing context report", () => {
    expect(usageContext(usage())).toEqual({ used: 76_000, size: 200_000 });
    expect(usageContext(usage({ context: { ...usage().context, stale: true } }))).toBeNull();
    expect(usageContext(usage({ context: { state: "unknown" } }))).toBeNull();
  });

  it("Should shorten token counts", () => {
    const short = (locale: Locale) =>
      [950, 76_000, 999_600, 1_250_000].map(value => formatTokens(value, locale));
    expect(short("en")).toEqual(["950", "76k", "1M", "1.3M"]);
    expect(short("pt-BR")).toEqual(["950", "76 mil", "1 mi", "1,3 mi"]);
  });
});
