// Invariant [UT-011]: check-in tool audit surfaces execution errors, error codes, matched required
// reads, and incomplete-read verdicts honestly without labeling failed/incomplete runs clean;
// snooze presets hide "Later today" at/after 17:00 local time and work cleanly after midnight.
import { describe, expect, it } from "vitest";

import {
  readStatusMeta,
  summarizeToolCalls,
  toolCallLine,
  toolCallRows,
  toolCallSummaryHasErrors,
  unreadSources,
  unsatisfiedReadReasonLabel,
  unsatisfiedReadRows,
  type CheckInToolCall,
} from "../agent-check-in-tool-calls";
import {
  SNOOZE_MAX_DAYS,
  buildProposalSnoozePresets,
  formatSnoozedUntilLabel,
  isLaterTodayAvailable,
  validateCustomSnoozeUntil,
} from "../proposal-snooze";

function toolCall(overrides: Partial<CheckInToolCall> = {}): CheckInToolCall {
  return {
    seq: 1,
    tool_id: "mcp__gmail__get_thread",
    backend: "mcp",
    mcp_server: "gmail",
    access: "read",
    decision: "allowed",
    outcome: "ok",
    effect: "none",
    duration_ms: 412,
    matched_read_ids: [],
    ...overrides,
  };
}

describe("agent-check-in-tool-calls [UT-011]", () => {
  it("Should count allowed errored calls separately from denied calls and format summary line honestly", () => {
    const calls: CheckInToolCall[] = [
      toolCall({ seq: 1, outcome: "ok", matched_read_ids: ["ana-thread"] }),
      toolCall({
        seq: 2,
        tool_id: "mcp__gmail__list_messages",
        outcome: "error",
        error_code: "auth_expired",
        duration_ms: 820,
      }),
      toolCall({
        seq: 3,
        tool_id: "mcp__gmail__send_message",
        access: "write",
        decision: "denied",
        deny_reason: "check_in_write_not_allowed",
        outcome: "denied",
        duration_ms: 0,
      }),
    ];

    const summary = summarizeToolCalls(calls);
    expect(summary).toEqual({
      total: 3,
      writes_done: 0,
      writes_maybe: 0,
      denied: 1,
      errors: 1,
    });
    expect(toolCallSummaryHasErrors(summary)).toBe(true);
    expect(toolCallLine(summary)).toBe("Check-in used 3 tools · 1 failed · 1 blocked");
  });

  it("Should hide the summary line when zero tools were called", () => {
    expect(toolCallLine({ total: 0, writes_done: 0, writes_maybe: 0, denied: 0, errors: 0 })).toBe(
      null
    );
    expect(toolCallLine(undefined)).toBe(null);
    expect(toolCallSummaryHasErrors({ total: 1, writes_done: 0, writes_maybe: 0, denied: 0 })).toBe(
      false
    );
  });

  it("Should project per-call outcome, error code, and matched required read IDs", () => {
    const rows = toolCallRows([
      toolCall({ seq: 1, outcome: "ok", matched_read_ids: ["ana-thread"], duration_ms: 412 }),
      toolCall({
        seq: 2,
        tool_id: "mcp__calendar__list_events",
        mcp_server: "google-calendar",
        outcome: "error",
        error_code: "rate_limited",
        duration_ms: 1500,
      }),
      toolCall({
        seq: 3,
        access: "write",
        decision: "denied",
        deny_reason: "check_in_write_not_allowed",
        outcome: "denied",
        duration_ms: 0,
      }),
    ]);

    expect(rows[0]).toMatchObject({
      title: "get thread",
      server: "gmail",
      access: "Read",
      allowed: true,
      decision: "Allowed",
      outcome: "ok",
      failed: false,
      matchedReadIds: ["ana-thread"],
      duration: "412 ms",
    });
    expect(rows[1]).toMatchObject({
      title: "list events",
      server: "google-calendar",
      allowed: true,
      outcome: "error",
      failed: true,
      errorCode: "rate_limited",
      duration: "1.5 s",
    });
    expect(rows[2]).toMatchObject({
      access: "Change",
      allowed: false,
      decision: "Not allowed in check-ins",
      failed: false,
    });
  });

  it("Should map read_status and unsatisfied read reason codes to truthful UI labels", () => {
    expect(readStatusMeta("ok")).toEqual({ label: "Verified clean", tone: "success" });
    expect(readStatusMeta("briefing")).toEqual({ label: "Briefing sent", tone: "info" });
    expect(readStatusMeta("incomplete_read")).toEqual({
      label: "Incomplete read",
      tone: "warning",
    });
    expect(readStatusMeta("failed")).toEqual({ label: "Tool error", tone: "destructive" });
    expect(readStatusMeta("skipped")).toEqual({ label: "Skipped", tone: "neutral" });
    expect(readStatusMeta("")).toBeNull();
    expect(readStatusMeta("unknown_status")).toBeNull();

    expect(unsatisfiedReadReasonLabel("expected_args_mismatch")).toBe(
      "Read did not match the expected arguments"
    );
    expect(unsatisfiedReadReasonLabel("coverage_incomplete")).toBe(
      "Read returned partial or incomplete results"
    );
    expect(unsatisfiedReadReasonLabel("read_access_required")).toBe(
      "Call was a change, not a read"
    );
    expect(unsatisfiedReadReasonLabel("missing_call")).toBe("Required read tool was not called");
    expect(unsatisfiedReadReasonLabel("tool_error")).toBe("Tool call returned an error");
  });

  it("Should count a read without a result as failed, like the daemon [UT-033]", () => {
    const calls = [
      toolCall({ seq: 1, outcome: "error", error_code: "timeout" }),
      toolCall({ seq: 2, outcome: "cancelled" }),
      toolCall({ seq: 3, outcome: "unknown" }),
      toolCall({ seq: 4, outcome: "running" }),
      toolCall({ seq: 5, access: "write", outcome: "unknown", effect: "maybe" }),
      toolCall({ seq: 6 }),
    ];

    expect(summarizeToolCalls(calls).errors).toBe(4);
    expect(toolCallRows(calls).map(row => [row.failed, row.errorCode])).toEqual([
      [true, "timeout"],
      [true, "cancelled"],
      [true, "unknown"],
      [true, "running"],
      [false, undefined],
      [false, undefined],
    ]);
  });

  it("Should give two equal failures one readable row and name each source once [UT-033]", () => {
    const failed = {
      read_id: "mcp__sentry__search_issues",
      reason: "call_incomplete",
      call_seq: 3,
      observed: true,
    };
    const reads = [failed, { ...failed, call_seq: 4 }, { ...failed, reason: "tool_error" }];

    expect(unsatisfiedReadRows(reads, "en")).toMatchObject([
      { name: "search issues", server: "sentry", reason: "The tool did not finish the call" },
      { name: "search issues", server: "sentry", reason: "Tool call returned an error" },
    ]);
    expect(
      unreadSources([...reads, { ...failed, read_id: "mcp__gmail__search_threads" }], "en")
    ).toBe("sentry and gmail");
    expect(unsatisfiedReadRows([failed], "pt-BR")[0]?.reason).toBe(
      "A ferramenta não terminou a chamada"
    );

    const declared = { read_id: "ana-thread", reason: "expected_args_mismatch" };
    expect(unsatisfiedReadRows([declared], "en")).toMatchObject([
      { name: "ana-thread", code: "expected_args_mismatch" },
    ]);
    expect(unreadSources([declared], "en")).toBe("");
  });
});

describe("proposal-snooze presets & bounds [UT-011]", () => {
  it("Should show Later today before 17:00 local (00:05 and 16:59) and hide it at/after 17:00", () => {
    const afterMidnight = new Date(2026, 11, 18, 0, 5, 0);
    expect(isLaterTodayAvailable(afterMidnight)).toBe(true);
    const midnightPresets = buildProposalSnoozePresets(afterMidnight);
    expect(midnightPresets.map(p => p.id)).toEqual(["1h", "later_today", "tomorrow_9am"]);
    expect(midnightPresets[1]?.until.getHours()).toBe(17);
    expect(midnightPresets[1]?.until.getDate()).toBe(18);

    const beforeFive = new Date(2026, 11, 18, 16, 59, 0);
    expect(isLaterTodayAvailable(beforeFive)).toBe(true);
    expect(buildProposalSnoozePresets(beforeFive).map(p => p.id)).toEqual([
      "1h",
      "later_today",
      "tomorrow_9am",
    ]);

    const atFive = new Date(2026, 11, 18, 17, 0, 0);
    expect(isLaterTodayAvailable(atFive)).toBe(false);
    expect(buildProposalSnoozePresets(atFive).map(p => p.id)).toEqual(["1h", "tomorrow_9am"]);

    const lateNight = new Date(2026, 11, 18, 23, 30, 0);
    expect(isLaterTodayAvailable(lateNight)).toBe(false);
    const latePresets = buildProposalSnoozePresets(lateNight);
    expect(latePresets.map(p => p.id)).toEqual(["1h", "tomorrow_9am"]);
    expect(latePresets[1]?.until.getDate()).toBe(19);
    expect(latePresets[1]?.until.getHours()).toBe(9);
  });

  it("Should validate custom snooze timestamps strictly within (now, now + 90d]", () => {
    const now = new Date(2026, 11, 18, 12, 0, 0);
    expect(validateCustomSnoozeUntil(null, now)).toMatch(/Pick a date/);
    expect(validateCustomSnoozeUntil(new Date(now.getTime() - 1_000), now)).toMatch(/future/);
    expect(validateCustomSnoozeUntil(new Date(now.getTime()), now)).toMatch(/future/);
    expect(validateCustomSnoozeUntil(new Date(now.getTime() + 60_000), now)).toBeNull();
    expect(
      validateCustomSnoozeUntil(
        new Date(now.getTime() + (SNOOZE_MAX_DAYS + 1) * 24 * 60 * 60 * 1000),
        now
      )
    ).toMatch(/90 days/);
  });

  it("Should format snoozed wake timestamps for today and tomorrow cleanly", () => {
    const now = new Date(2026, 11, 18, 10, 0, 0);
    const todayFive = new Date(2026, 11, 18, 17, 0, 0).toISOString();
    const tomorrowNine = new Date(2026, 11, 19, 9, 0, 0).toISOString();
    expect(formatSnoozedUntilLabel(todayFive, now)).toMatch(/^Today /);
    expect(formatSnoozedUntilLabel(tomorrowNine, now)).toMatch(/^Tomorrow /);
  });
});
