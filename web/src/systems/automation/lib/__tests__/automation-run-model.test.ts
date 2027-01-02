// Suite: Automation detail models
// Invariant: the run list, Last ran and Inspect render only what the daemon recorded — an open
// link needs the id it points at, a duration needs both timestamps, a scheduled reservation is
// not a run that started, the sample event overlays every exact-match path, and a run names the
// project it was attributed to (User for `""`, Unknown project when unattributable — never User).
// Boundary IN: persisted runs, jobs and triggers. Boundary OUT: rendering (automation-detail-panel).
import { describe, expect, it } from "vitest";

import { automationLastRanAt } from "../automation-detail";
import { automationRunProject, buildAutomationRunView } from "../automation-run-model";
import {
  buildAutomationDiagnostics,
  buildTriggerEnvelopeSample,
} from "../automation-inspect-model";
import { lateOrdersJob, quietRun } from "../../mocks/check-fixtures";
import {
  deployWebhookTrigger,
  makeDetailRun,
  makeDetailTrigger,
  morningDigestJob,
  nightlyDeliveryJob,
} from "../../mocks/detail-fixtures";
import { linkedActionJob } from "../../mocks/linked-action-fixtures";

describe("buildAutomationRunView", () => {
  it("Should give one quiet line to many checks that found nothing, and a full row otherwise", () => {
    expect(buildAutomationRunView(quietRun, lateOrdersJob, undefined, "en")).toMatchObject({
      glyph: "idle",
      statusLabel: "No change",
      quiet: { count: 47, since: "2026-10-05T15:30:00Z" },
    });
    // An older CompozyOS sends no count, so the run keeps its row.
    const { quiet_count: _count, quiet_since: _since, ...older } = quietRun;
    expect(buildAutomationRunView(older, lateOrdersJob, undefined, "en").quiet).toBeUndefined();
  });
  it("Should show provider actions and pending decisions without tool arguments", () => {
    const run = makeDetailRun({
      metadata: {
        actions: [
          { backend: "acp", tool_id: "edit", outcome: "ok" },
          {
            tool_id: "mail.send",
            decision: "held",
            outcome: "awaiting_approval",
            args_preview: "secret",
          },
          { tool_id: "delete", outcome: "denied", deny_reason: "permission_denied" },
          null,
          { tool_id: 123 },
        ],
      },
    });
    const lines = buildAutomationRunView(run, morningDigestJob, undefined, "en").drawerLines;
    expect(lines.slice(1).map(line => line.text)).toEqual([
      "edit completed.",
      "mail.send is waiting for approval.",
      "delete was blocked. (permission_denied)",
    ]);
    expect(
      buildAutomationRunView(run, morningDigestJob, undefined, "pt-BR").drawerLines[2]?.text
    ).toBe("mail.send aguarda aprovação.");
  });
  it("Should put the result of the linked action in the details of its run", () => {
    const run = makeDetailRun({
      job_id: linkedActionJob.id,
      metadata: {
        action_id: "draft-replies",
        action_state: "refused",
        action_reason: "action_missing",
      },
    });
    const lines = buildAutomationRunView(run, linkedActionJob, undefined, "en").drawerLines;
    expect(lines).toContainEqual({
      id: "linked-action",
      text: "Action not found: draft-replies. It was renamed or removed from HEARTBEAT.md.",
      tone: "default",
    });
  });

  it.each([
    { name: "session", run: makeDetailRun(), link: { kind: "session", id: "sess_9f2a1c" } },
    {
      name: "archived task",
      run: makeDetailRun({ status: "delegated", session_id: undefined, task_id: "task_42" }),
      link: null,
    },
    {
      name: "nothing recorded",
      run: makeDetailRun({ status: "scheduled", session_id: undefined }),
      link: null,
    },
  ])("Should open only what the daemon recorded: $name", ({ run, link }) => {
    const view = buildAutomationRunView(run, morningDigestJob);
    if (link === null) expect(view.link).toBeNull();
    else expect(view.link).toMatchObject(link);
  });

  it("Should keep historical task runs readable without linking to a removed task route", () => {
    const view = buildAutomationRunView(
      makeDetailRun({ status: "delegated", session_id: undefined, task_id: "task_42" }),
      morningDigestJob
    );

    expect(view.link).toBeNull();
    expect(view.icon).toBe("task");
    expect(view.meta).toEqual({ text: "Archived task", monoId: "task_42" });
    expect(view.drawerLines[0]?.text).toBe(
      "Created a historical task record. Past run details stay readable here."
    );
  });

  it.each([
    { name: "both timestamps", run: makeDetailRun(), duration: "42s" },
    {
      name: "no end",
      run: makeDetailRun({ status: "running", ended_at: undefined }),
      duration: "—",
    },
    { name: "no start", run: makeDetailRun({ started_at: undefined }), duration: "—" },
  ])("Should show a duration only with $name", ({ run, duration }) => {
    expect(buildAutomationRunView(run, morningDigestJob).duration).toBe(duration);
  });

  it("Should hand a job's Loop run to its loop run in the Loop's project", () => {
    const view = buildAutomationRunView(
      makeDetailRun({
        status: "delegated",
        job_id: "nightly-delivery",
        session_id: undefined,
        loop_run_id: "looprun_8f3a2b",
        ended_at: undefined,
      }),
      nightlyDeliveryJob
    );

    expect(view.statusLabel).toBe("Handed off");
    expect(view.glyph).toBe("delegated");
    expect(view.link).toEqual({
      kind: "loop-run",
      id: "looprun_8f3a2b",
      label: "Open loop run",
      workspaceId: "ws_checkout_api",
    });
    expect(view.drawerLines[0]?.text).toBe(
      "Handed to software-delivery. The Loop owns the rest of the run."
    );
  });
});

describe("automationRunProject", () => {
  const names = new Map([["ws_a", "checkout-api"]]);

  it("Should name the recorded project, User for runs without one, and never coerce unknown", () => {
    expect(
      automationRunProject({ attribution: "recorded", workspace_id: "ws_a" }, names)
    ).toMatchObject({ kind: "project", name: "checkout-api" });
    expect(automationRunProject({ attribution: "derived", workspace_id: "" }, names)).toMatchObject(
      { kind: "user", name: "User" }
    );
    expect(
      automationRunProject({ attribution: "unknown", workspace_id: undefined }, names)
    ).toEqual({ kind: "unknown", name: "Unknown project" });
    expect(automationRunProject({ attribution: "unknown", workspace_id: "" }, names).kind).toBe(
      "unknown"
    );
  });

  it("Should carry the attributed project onto the run row only when asked", () => {
    const run = makeDetailRun({ attribution: "unknown", workspace_id: undefined });
    expect(buildAutomationRunView(run, morningDigestJob).project).toBeUndefined();
    expect(
      buildAutomationRunView(run, morningDigestJob, item => automationRunProject(item, names))
        .project?.kind
    ).toBe("unknown");
  });
});

describe("automationLastRanAt", () => {
  it("Should skip scheduled reservations and runs without a start", () => {
    expect(
      automationLastRanAt([
        makeDetailRun({ id: "a", started_at: "2026-10-05T09:00:00Z" }),
        makeDetailRun({ id: "b", status: "scheduled", started_at: "2026-10-09T09:00:00Z" }),
        makeDetailRun({ id: "c", started_at: undefined }),
        makeDetailRun({ id: "d", started_at: "2026-10-06T09:00:00Z" }),
      ])
    ).toBe("2026-10-06T09:00:00Z");
    expect(automationLastRanAt([])).toBeNull();
  });
});

describe("Inspect model", () => {
  it("Should overlay nested data.* filter paths and envelope fields onto the sample event", () => {
    const sample = buildTriggerEnvelopeSample(
      makeDetailTrigger({
        event: "ext.release.completed",
        filter: { source: "extension", "data.metadata.step": "complete" },
      })
    );

    expect(sample.kind).toBe("ext.release.completed");
    expect(sample.source).toBe("extension");
    expect(sample.workspace_id).toBe("ws_checkout_api");
    expect(sample.data).toEqual(expect.objectContaining({ metadata: { step: "complete" } }));
    expect(buildTriggerEnvelopeSample(deployWebhookTrigger).data).toEqual(
      expect.objectContaining({ action: "deploy", branch: "main", endpoint: "deploy--wbh_abc123" })
    );
  });

  it.each([
    { entity: morningDigestJob, kind: "job · cron", target: "agent · summarizer" },
    { entity: nightlyDeliveryJob, kind: "job · cron", target: "loop · software-delivery" },
    { entity: deployWebhookTrigger, kind: "trigger · webhook", target: "agent · deployer" },
  ])("Should name $entity.name in the daemon's terms", ({ entity, kind, target }) => {
    const tiles = Object.fromEntries(
      buildAutomationDiagnostics(entity).map(tile => [tile.id, tile.value])
    );
    expect(tiles.kind).toBe(kind);
    expect(tiles.target).toBe(target);
  });
});
