// Suite: palette domain search projection
// Invariant: domain rows honor the destination (a project, User — never an aggregate — or All
// projects) in filters and labels, per-domain landing routes, extension rows that name a
// disabled state instead of a health word, automation rows of both kinds, server catalog totals,
// and an optional visible cap without a numeric sentinel for uncapped pushed views.
// Owning layer: unit — the domain-search helpers.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { Clock3, Radio } from "@compozy/ui/icons";
import { describe, expect, it } from "vitest";

import { buildWorktreeFixture } from "@/systems/workspace/mocks/worktree-fixtures";
import type { AutomationView } from "@/systems/automation";
import { automationStoryJobs, automationStoryTriggers } from "@/systems/automation/mocks";
import { storyWorkspaceIds } from "@/storybook/fintech-scenario";

import type { CmdPaletteRankSignals } from "../cmd-palette-types";
import {
  agentRoute,
  extensionRowDetail,
  loopRoute,
  marketplaceEntryRoute,
  paletteWorkspaceCatalogFilters,
  projectAutomationRows,
  projectWorktreeRows,
  section,
  terminalRoute,
  vaultRoute,
  workspaceLabel,
  paletteAutomationViews,
} from "../os-palette-domain-search";

const TEST_WEIGHTS = JSON.parse(
  readFileSync(
    resolve(process.cwd(), "../internal/cmdpalette/testdata/ranking_weights_v1.json"),
    "utf8"
  )
) as CmdPaletteRankSignals["weights"];

const SIGNALS: CmdPaletteRankSignals = {
  profile_lens: { profile_lens_id: "00000000000000000000000000", profile_name: "default" },
  weights: TEST_WEIGHTS,
  usage: [],
  query_hits: [],
  pins: [],
  revision: "ps_test",
};

function seed(label: string, index: number) {
  return {
    stableKey: `loop:${index}`,
    id: `loop:${index}`,
    label,
    group: "Loops",
    subtype: "path" as const,
    row: {
      key: `loop:${index}`,
      label,
      app: "loops" as const,
      route: loopRoute(`loop-${index}`),
    },
  };
}

describe("os-palette-domain-search helpers", () => {
  it("Should build identity-bearing routes for concrete entities", () => {
    expect(loopRoute("Release / Ops", "ws-a")).toEqual({
      pathname: "/loops/Release%20%2F%20Ops",
      search: { workspace: "ws-a" },
    });
    expect(agentRoute("agent/ops")).toEqual({ pathname: "/agents/agent%2Fops", search: {} });
    expect(terminalRoute("term/4f21")).toEqual({
      pathname: "/terminal/term%2F4f21",
      search: {},
    });

    const sameNameRoutes = ["loop-a", "loop-b"].map(name => loopRoute(name));
    expect(sameNameRoutes).toEqual([
      { pathname: "/loops/loop-a", search: {} },
      { pathname: "/loops/loop-b", search: {} },
    ]);
  });

  it("Should carry marketplace origin, scope and installed identity into the detail route", () => {
    expect(
      marketplaceEntryRoute({
        entryId: "ops/extension",
        installedName: "ops-extension",
        source: "compozy-catalog",
        profileName: "marketing",
        scope: { kind: "project", workspaceId: "ws-a" },
        workspaceId: "ws-a",
      })
    ).toEqual({
      pathname: "/marketplace/ops%2Fextension",
      search: {
        installed_name: "ops-extension",
        source: "compozy-catalog",
        profile: "marketing",
        scope: "workspace",
        workspace_id: "ws-a",
      },
    });
  });

  it("Should route a marketplace entry outside a project to the user scope", () => {
    expect(
      marketplaceEntryRoute({
        entryId: "ops/extension",
        scope: { kind: "user" },
        workspaceId: "@user",
      })
    ).toEqual({ pathname: "/marketplace/ops%2Fextension", search: { scope: "user" } });
  });

  it("Should read a disabled extension row as disabled, never as a health word", () => {
    expect(extensionRowDetail({ enabled: false, state: "disabled", health: "healthy" })).toBe(
      "disabled"
    );
    expect(extensionRowDetail({ enabled: false, state: "disabled", health: "unknown" })).toBe(
      "disabled"
    );
    expect(extensionRowDetail({ enabled: true, state: "active", health: "unhealthy" })).toBe(
      "unhealthy"
    );
  });

  it("Should select a Vault secret by ref instead of filtering by its display name", () => {
    expect(vaultRoute("vault:providers/ops/api-token")).toEqual({
      pathname: "/vault",
      search: { ref: "vault:providers/ops/api-token" },
    });
  });

  it("Should list both automation kinds with the start glyph and sentence [UT-111]", () => {
    const base = {
      does: "agent",
      enabled: true,
      source: "dynamic",
      profileName: "default",
      canEdit: true,
    } as const;
    const views: AutomationView[] = [
      {
        ...base,
        kind: "job",
        id: "digest/am",
        name: "morning-digest",
        start: "schedule",
        sentence: [
          { text: "Every weekday at 09:00 UTC", emphasis: true },
          { text: ", ask ", emphasis: false },
          { text: "summarizer", emphasis: true },
          { text: ".", emphasis: false },
        ],
        scope: "global",
        canRunNow: true,
        detailPath: "/automations/jobs/digest%2Fam",
      },
      {
        ...base,
        kind: "trigger",
        id: "trg-1",
        name: "summarize-failures",
        start: "event",
        sentence: [
          { text: "When ", emphasis: false },
          { text: "a session stops", emphasis: true },
          { text: ", ask summarizer.", emphasis: false },
        ],
        scope: "workspace",
        workspaceId: "ws-a",
        canRunNow: false,
        detailPath: "/automations/triggers/trg-1",
      },
    ];

    const rows = projectAutomationRows(views, { kind: "all" }, new Map([["ws-a", "Alpha"]]), "en");

    expect(rows).toEqual([
      {
        key: "job:digest/am",
        label: "morning-digest",
        detail: "Every weekday at 09:00 UTC, ask summarizer.",
        workspaceLabel: "User",
        app: "automations",
        icon: Clock3,
        route: { pathname: "/automations/jobs/digest%2Fam", search: {} },
      },
      {
        key: "trigger:trg-1",
        label: "summarize-failures",
        detail: "When a session stops, ask summarizer.",
        workspaceLabel: "Alpha",
        app: "automations",
        icon: Radio,
        route: { pathname: "/automations/triggers/trg-1", search: {} },
        workspaceId: "ws-a",
      },
    ]);
  });

  it("Should scope catalog filters to one project, User, or every project", () => {
    const project = { kind: "project", workspaceId: "ws-a" } as const;
    expect(paletteWorkspaceCatalogFilters(project)).toEqual({
      scope: "workspace",
      workspace_id: "ws-a",
    });
    expect(paletteWorkspaceCatalogFilters({ kind: "all" })).toEqual({});
  });

  it("Should read only workspace-less items under User, never the aggregate", () => {
    expect(paletteWorkspaceCatalogFilters({ kind: "user" })).toEqual({ scope: "global" });
  });

  it("Should label rows only under All projects, naming project-less rows User", () => {
    const names = new Map([["ws-a", "Alpha"]]);
    expect(
      workspaceLabel({ kind: "project", workspaceId: "ws-a" }, "ws-a", names, "en")
    ).toBeUndefined();
    expect(workspaceLabel({ kind: "user" }, undefined, names, "en")).toBeUndefined();
    expect(workspaceLabel({ kind: "all" }, "ws-a", names, "en")).toBe("Alpha");
    expect(workspaceLabel({ kind: "all" }, undefined, names, "en")).toBe("User");
    expect(workspaceLabel({ kind: "all" }, undefined, names, "pt-BR")).toBe("Usuário");
  });

  it("Should keep the server catalog total when the visible list is capped", () => {
    const seeds = Array.from({ length: 4 }, (_, index) => seed(`Loop ${index}`, index));
    const projected = section(
      "Loops",
      seeds,
      { isLoading: false, isError: false },
      true,
      "",
      SIGNALS,
      { limit: 2, catalogTotal: 40 }
    );
    expect(projected.rows).toHaveLength(2);
    expect(projected.total).toBe(40);
  });

  it("Should leave a pushed domain uncapped when no limit is supplied", () => {
    const seeds = Array.from({ length: 4 }, (_, index) => seed(`Loop ${index}`, index));
    const projected = section(
      "Loops",
      seeds,
      { isLoading: false, isError: false },
      true,
      "",
      SIGNALS
    );
    expect(projected.rows).toHaveLength(4);
    expect(projected.total).toBe(4);
  });
});

describe("section", () => {
  it("Should state a failed group in the locale without the transport text", () => {
    const failed = { isLoading: false, isError: true, error: new Error("Failed to fetch") };
    const read = (locale: "en" | "pt-BR") =>
      section("Cases", [], failed, true, "auth", SIGNALS, {}, locale).error;
    expect(read("en")).toBe("Couldn’t load cases.");
    expect(read("pt-BR")).toBe("Não foi possível carregar casos.");
  });
});

describe("paletteAutomationViews", () => {
  it("Should name the project in the sentence even without the All projects label index", () => {
    const views = paletteAutomationViews(automationStoryJobs, automationStoryTriggers, {
      names: new Map(),
      projects: [{ id: storyWorkspaceIds.hq, name: "checkout-api" }],
    });
    const rows = projectAutomationRows(
      views,
      { kind: "project", workspaceId: storyWorkspaceIds.hq },
      new Map(),
      "en"
    );
    const rerun = rows.find(row => row.label === "rerun-delivery");
    expect(rerun?.detail).toBe(
      "When a session stops in checkout-api with an error, start the Loop software-delivery."
    );
    const localized = paletteAutomationViews(
      automationStoryJobs,
      automationStoryTriggers,
      {
        names: new Map(),
        projects: [{ id: storyWorkspaceIds.hq, name: "checkout-api" }],
      },
      "pt-BR"
    );
    const translated = projectAutomationRows(
      localized,
      { kind: "project", workspaceId: storyWorkspaceIds.hq },
      new Map(),
      "pt-BR"
    ).find(row => row.key === rerun?.key);
    expect(translated?.detail).toContain("uma sessão termina");
    expect(translated?.detail).toContain("checkout-api");
    expect(translated?.route).toEqual(rerun?.route);
    expect(rerun?.workspaceLabel).toBeUndefined();
    expect(rows.map(row => row.label)).toEqual(views.map(view => view.name));
  });
});

// Palette projection owns selectable rows and their total, independently of
// the shared query retaining removed records for session binding resolution.
describe("projectWorktreeRows", () => {
  it("Should name the branch only when it differs from the worktree", () => {
    const rows = projectWorktreeRows(
      [
        buildWorktreeFixture({ id: "wt-same", name: "checkout-fix", branch: "checkout-fix" }),
        buildWorktreeFixture({ id: "wt-other", name: "checkout", branch: "fix/checkout" }),
      ],
      () => undefined
    );
    expect(rows.map(({ row }) => row.detail)).toEqual([undefined, "fix/checkout"]);
  });

  it("Should omit removed worktrees before building and counting rows", () => {
    const ready = buildWorktreeFixture({ id: "wt-ready", name: "ready", state: "ready" });
    const removed = buildWorktreeFixture({ id: "wt-removed", name: "removed", state: "removed" });
    const rows = projectWorktreeRows([ready, removed], () => "Project");
    const view = section(
      "Worktrees",
      rows,
      { isLoading: false, isError: false },
      true,
      "",
      SIGNALS,
      { catalogTotal: rows.length }
    );
    expect(view.total).toBe(1);
    expect(view.rows.map(row => row.label)).toEqual(["ready"]);
    expect(view.rows[0]?.worktreeSelection?.worktreeId).toBe("wt-ready");
  });
});
