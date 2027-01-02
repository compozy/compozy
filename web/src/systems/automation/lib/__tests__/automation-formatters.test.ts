import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  automationLastRunLabel,
  automationLastRunMeta,
  automationRunSkipReason,
  automationSkipReasonLabel,
  automationSourceLabel,
  automationRunStateGlyph,
  catchUpPolicyLabel,
  describeFireLimit,
  describeRetryPlain,
  formatPromptPreview,
  formatRelativeTime,
  formatRunDuration,
  humanizeFireWindow,
} from "../automation-formatters";
import { AutomationApiError } from "../../adapters/automation-api-error";
import { newIssueOffTrigger } from "../../mocks/check-fixtures";
import {
  checkTestFailure,
  checkTestOutcome,
  describeQuietChecks,
  triggerOffReason,
} from "../automation-check-results";
import { linkedActionRunText } from "../automation-linked-action";

describe("automation formatter helpers", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-04-11T10:00:00Z"));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("formats relative times across empty, invalid, future, and past values", () => {
    const now = Date.parse("2026-04-11T10:00:00Z");
    expect(formatRelativeTime(undefined, now)).toBe("Not scheduled");
    expect(formatRelativeTime("not-a-date", now)).toBe("not-a-date");
    expect(formatRelativeTime("2026-04-11T10:00:00Z", now)).toBe("Now");
    expect(formatRelativeTime("2026-04-11T10:20:00Z", now)).toBe("In 20m");
    expect(formatRelativeTime("2026-04-11T08:00:00Z", now)).toBe("2h ago");
    expect(formatRelativeTime("2026-04-14T10:00:00Z", now)).toBe("In 3d");
  });

  it("formats fire-limit, status, and source labels", () => {
    expect(describeFireLimit({ max: 12, window: "1h" })).toBe("Up to 12 runs per hour");
    expect(describeFireLimit({ max: 1, window: "1h" })).toBe("Up to 1 run per hour");
    expect(
      formatRunDuration({
        started_at: "2026-04-11T10:00:00Z",
        ended_at: "2026-04-11T10:02:14Z",
      } as never)
    ).toBe("2m 14s");
    expect(
      formatPromptPreview("Review the session transcript and summarize follow-up actions.", 20)
    ).toBe("Review the session...");
    expect(automationRunStateGlyph("scheduled")).toBe("queued");
    expect(automationRunStateGlyph("running")).toBe("running");
    expect(automationRunStateGlyph("delegated")).toBe("delegated");
    expect(automationRunStateGlyph("completed")).toBe("done");
    expect(automationRunStateGlyph("failed")).toBe("failed");
    expect(automationRunStateGlyph("canceled")).toBe("stopped");
    expect(automationSourceLabel("config")).toBe("From config");
    expect(automationSourceLabel("package")).toBe("From package");
    expect(automationSourceLabel("dynamic")).toBe("Created here");
  });

  it("Should format reliability in plain words across singular, plural, and unknown windows", () => {
    expect(humanizeFireWindow("1h")).toBe("hour");
    expect(humanizeFireWindow("30m")).toBe("30 minutes");
    expect(humanizeFireWindow("calendar-day")).toBe("calendar-day");
    expect(describeRetryPlain({ strategy: "none", max_retries: 0, base_delay: "" })).toBe(
      "No retries"
    );
    expect(describeRetryPlain({ strategy: "backoff", max_retries: 2, base_delay: "5s" })).toBe(
      "Up to 2, waiting longer each time"
    );
  });

  it("labels catch-up policies and never surfaces the removed skip value", () => {
    expect(catchUpPolicyLabel()).toBe("Default");
    expect(catchUpPolicyLabel(undefined)).toBe("Default");
    expect(catchUpPolicyLabel("skip_missed")).toBe("Skip missed");
    expect(catchUpPolicyLabel("coalesce")).toBe("Catch up once");
    expect(catchUpPolicyLabel("replay")).toBe("Run every missed time");
    expect(catchUpPolicyLabel("run_once_on_catchup")).toBe("Run once, then continue");
    expect(catchUpPolicyLabel("skip_missed")).not.toBe("skip");
  });

  it("recognizes durable skip reasons only on canceled runs and maps the label", () => {
    expect(
      automationRunSkipReason({ status: "canceled", metadata: { reason: "self_overlap" } } as never)
    ).toBe("self_overlap");
    expect(
      automationRunSkipReason({
        status: "canceled",
        metadata: { reason: "misfire_grace_exceeded" },
      } as never)
    ).toBe("misfire_grace_exceeded");
    expect(
      automationRunSkipReason({ status: "canceled", metadata: { reason: "no inputs" } } as never)
    ).toBe("no inputs");

    // A known reason on a non-canceled run is ignored (no invented skip status).
    expect(
      automationRunSkipReason({
        status: "completed",
        metadata: { reason: "self_overlap" },
      } as never)
    ).toBeNull();
    expect(
      automationRunSkipReason({
        status: "running",
        metadata: { reason: "misfire_grace_exceeded" },
      } as never)
    ).toBeNull();

    // Canceled runs without a known reason are not skips either.
    expect(
      automationRunSkipReason({ status: "canceled", metadata: { reason: "unknown" } } as never)
    ).toBeNull();
    expect(automationRunSkipReason({ status: "canceled", metadata: {} } as never)).toBeNull();
    expect(automationRunSkipReason({ status: "canceled" } as never)).toBeNull();

    expect(automationSkipReasonLabel("self_overlap")).toBe("Skipped");
    expect(automationSkipReasonLabel("misfire_grace_exceeded")).toBe("Missed");
    expect(automationSkipReasonLabel("no inputs")).toBe("No inputs");
  });

  it.each([
    ["concurrency_limit", "Queue full", "Fila cheia"],
    ["fire_limit", "Run limit", "Limite de execuções"],
    ["sign_in_required", "Sign-in required", "Login necessário"],
  ] as const)("shows the reason for a canceled event in both languages (%s)", (reason, en, pt) => {
    expect(automationRunSkipReason({ status: "canceled", metadata: { reason } } as never)).toBe(
      reason
    );
    expect(automationSkipReasonLabel(reason, "en")).toBe(en);
    expect(automationSkipReasonLabel(reason, "pt-BR")).toBe(pt);
  });

  it.each([
    ["no_change", "No change", "Sem mudança"],
    ["baseline", "First check", "Primeira verificação"],
    ["filtered", "No match", "Sem correspondência"],
    ["check_failed", "Check failed", "A verificação falhou"],
    ["pending", "Skipped", "Ignorada"],
    ["a_later_result", "Skipped", "Ignorada"],
  ] as const)("UT-034 names a run that the check stopped (%s)", (result, en, pt) => {
    const reason = automationRunSkipReason({
      status: "canceled",
      metadata: {},
      precheck_result: result,
    } as never);
    expect(reason).not.toBeNull();
    expect(automationSkipReasonLabel(reason!, "en")).toBe(en);
    expect(automationSkipReasonLabel(reason!, "pt-BR")).toBe(pt);
  });

  it.each([
    ["changed", 1, "start", "1 change. A run would start."],
    ["changed", 2, "start", "2 changes. A run would start."],
    ["changed", 0, "start", "Something changed. A run would start."],
    ["no_change", 0, "quiet", "No change. Nothing would start."],
    ["baseline", 0, "quiet", "This is the first check. It would only save how things are now."],
    ["filtered", 1, "quiet", "The change does not match the conditions. Nothing would start."],
    ["pending", 1, "quiet", "An earlier change still waits for its run."],
    ["check_failed", 0, "problem", "Couldn’t do the check."],
    ["a_later_result", 0, "quiet", "The check is complete."],
  ] as const)("UT-034 says what a test found (%s, %i)", (result, change_count, kind, text) => {
    expect(checkTestOutcome({ result, change_count } as never, "en")).toEqual({ kind, text });
  });

  it("UT-034 says why a test failed and shows the message of an unknown code", () => {
    expect(
      checkTestFailure(new AutomationApiError("refused", 400, "precheck_private_address"), "en")
    ).toEqual({
      kind: "problem",
      text: "The address is in a private network",
      detail: "CompozyOS reads only public addresses. Choose another address or use a script.",
    });
    expect(
      checkTestFailure(new AutomationApiError("refused", 403, "precheck_not_approved"), "en").text
    ).toBe("This script changed after its approval");
    expect(
      checkTestFailure(new AutomationApiError("The source is slow.", 502, "later_code"), "en")
    ).toEqual({
      kind: "problem",
      text: "Couldn’t do the check.",
      detail: "The source is slow.",
    });
  });

  it("UT-034 counts quiet checks in one line with their start", () => {
    expect(describeQuietChecks({ count: 1, since: null }, "en")).toBe("Checked 1 time");
    expect(describeQuietChecks({ count: 47, since: null }, "pt-BR")).toBe("Verificado 47 vezes");
    expect(describeQuietChecks({ count: 47, since: "2026-04-10T15:30:00Z" }, "en")).toMatch(
      /^Checked 47 times since Apr \d+, 2026/
    );
  });

  it("UT-034 says why a trigger turned itself off, also for an unknown reason", () => {
    expect(triggerOffReason(newIssueOffTrigger, "en")).toEqual({
      text: "The GitHub extension is not available, so nothing reads the issues. Add it again, and then turn this on.",
      needsExtension: true,
    });
    expect(
      triggerOffReason({ ...newIssueOffTrigger, disabled_reason: "later_reason" } as never, "en")
    ).toEqual({
      text: "CompozyOS turned it off because it could not start. Check its settings, and then turn it on.",
      needsExtension: false,
    });
    expect(triggerOffReason({ ...newIssueOffTrigger, enabled: true }, "en")).toBeNull();
    expect(
      triggerOffReason({ ...newIssueOffTrigger, disabled_reason: undefined }, "en")
    ).toBeNull();
  });

  it.each([
    ["queued", undefined, "Action sort: sent to the agent."],
    ["skipped", "not_proposed", "Action sort did not run. The check did not ask for it."],
    ["refused", "unapproved", "Action sort did not run. It needs permission in HEARTBEAT.md."],
    ["refused", "no_main", "Action sort did not run. The agent had no main session."],
    ["refused", "inactive", "Action sort did not run. The agent was paused or did not check in."],
    ["refused", "limit", "Action sort did not run. The agent reached a limit."],
    ["refused", "queue_full", "Action sort did not run. The queue of the agent was full."],
    [
      "refused",
      "action_missing",
      "Action not found: sort. It was renamed or removed from HEARTBEAT.md.",
    ],
    [
      "refused",
      "job_changed",
      "Action sort did not run. The schedule or the action changed during the check.",
    ],
    ["refused", "later_reason", "Action sort did not run."],
    ["later_state", undefined, "Action sort: this version cannot read the result."],
  ])("UT-034 says what a run did with its action (%s, %s)", (state, reason, text) => {
    const metadata = { action_id: "sort", action_state: state, action_reason: reason };
    expect(linkedActionRunText(metadata, "en")).toBe(text);
  });

  it("UT-034 says nothing about an action before a decision or without a link", () => {
    expect(linkedActionRunText({ action_id: "sort" }, "en")).toBeNull();
    expect(linkedActionRunText({ action_state: "queued" }, "en")).toBeNull();
    expect(linkedActionRunText(undefined, "en")).toBeNull();
  });

  it("labels a last run's durable skip before its status", () => {
    expect(automationLastRunLabel({ status: "canceled", skipReason: "self_overlap" })).toBe(
      "Skipped"
    );
    expect(
      automationLastRunLabel({ status: "canceled", skipReason: "misfire_grace_exceeded" })
    ).toBe("Missed");
    expect(automationLastRunLabel({ status: "canceled" })).toBe("Canceled");
  });

  it("words the row's last-run truth with danger only for failures", () => {
    const at = "2026-10-07T02:00:01Z";
    expect(automationLastRunMeta({ status: "failed", startedAt: at })).toEqual({
      tone: "destructive",
      glyph: "fail",
      text: "Last run failed",
      at,
    });
    expect(automationLastRunMeta({ status: "canceled", skipReason: "self_overlap" })).toEqual({
      tone: "neutral",
      glyph: "skip",
      text: "Last run skipped — the one before was still going",
    });
    expect(
      automationLastRunMeta({ status: "canceled", skipReason: "misfire_grace_exceeded" })?.text
    ).toBe("Last run missed — The start window expired");
    expect(automationLastRunMeta({ status: "canceled", skipReason: "no inputs" })?.text).toBe(
      "Last run skipped — the input command found no work"
    );
    expect(automationLastRunMeta({ status: "canceled", startedAt: at })?.text).toBe(
      "Last run canceled"
    );
    expect(automationLastRunMeta({ status: "running", startedAt: at })).toEqual({
      tone: "neutral",
      glyph: null,
      text: "Running now",
    });
    expect(automationLastRunMeta({ status: "delegated", startedAt: at })?.text).toBe(
      "Last run handed off"
    );
    expect(automationLastRunMeta({ status: "completed", startedAt: at })?.text).toBe(
      "Last run completed"
    );
    expect(automationLastRunMeta(undefined)).toBeNull();
  });
});
