// Suite: Settings Hooks section retired-state rendering (S10).
// Invariant: retired hooks from HookCatalogPayload or saved config stay listed, disabled, and
// preserved without delete pressure or whole-page error styling, naming replacements and calling
// out task.run.pre_claim safety hooks clearly.
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { HookCatalogEntry, SettingsHookEntry } from "@/systems/settings";

import { HooksSection } from "../-hooks-section";

const LIVE_HOOK: SettingsHookEntry = {
  name: "audit-log",
  declaration: {
    name: "audit-log",
    event: "loop.execution.completed",
    mode: "async",
    enabled: true,
    matcher: {},
    command: "node",
    args: ["./hooks/audit.js"],
  },
  source_metadata: {
    available_targets: ["global-config"],
    effective_source: { kind: "global-config", scope: "user" },
  },
};

const CATALOG_RETIRED: HookCatalogEntry[] = [
  {
    name: "notify-on-finish",
    event: "task.run.completed",
    mode: "async",
    source: "config",
    order: 0,
    priority: 100,
    required: false,
    matcher: {},
    retired: true,
    retirement_replacement: "loop.execution.completed",
  },
  {
    name: "block-weekend-deploys",
    event: "task.run.pre_claim",
    mode: "sync",
    source: "config",
    order: 0,
    priority: 100,
    required: true,
    matcher: {},
    retired: true,
    retirement_replacement: "loop.execution.pre_claim",
  },
  {
    name: "legacy-blocked",
    event: "task.blocked",
    mode: "async",
    source: "config",
    order: 0,
    priority: 100,
    required: false,
    matcher: {},
    retired: true,
  },
];

describe("HooksSection retired hooks (S10)", () => {
  it("Should render retired catalog hooks disabled and preserved with replacement guidance", () => {
    render(
      <HooksSection
        canMutate
        catalogHooks={CATALOG_RETIRED}
        hookError={null}
        hooks={[LIVE_HOOK]}
        onToggle={vi.fn()}
        pendingHookName={null}
      />
    );

    // Live hook keeps its switch.
    expect(screen.getByTestId("settings-page-hooks-row-audit-log-toggle")).toBeInTheDocument();

    // Retired hook with replacement: no switch, no delete pressure, names replacement.
    expect(
      screen.queryByTestId("settings-page-hooks-row-notify-on-finish-toggle")
    ).not.toBeInTheDocument();
    expect(
      screen.getByTestId("settings-page-hooks-row-notify-on-finish-retired")
    ).toHaveTextContent("Use loop.execution.completed.");
    expect(
      screen.getByTestId("settings-page-hooks-row-notify-on-finish-retired-badge")
    ).toHaveTextContent("Retired");

    // Safety veto hook: calls out veto stop and names loop.execution.pre_claim.
    expect(
      screen.queryByTestId("settings-page-hooks-row-block-weekend-deploys-toggle")
    ).not.toBeInTheDocument();
    expect(
      screen.getByTestId("settings-page-hooks-row-block-weekend-deploys-retired")
    ).toHaveTextContent("Safety hook no longer vetoes claims. Use loop.execution.pre_claim.");
    expect(
      screen.getByTestId("settings-page-hooks-row-block-weekend-deploys-retired-badge")
    ).toHaveTextContent("Safety hook retired");

    // Retired hook without replacement: plain no-replacement message.
    expect(screen.getByTestId("settings-page-hooks-row-legacy-blocked-retired")).toHaveTextContent(
      "Retired — no replacement."
    );

    // No whole-page error message and no delete buttons.
    expect(screen.queryByTestId("settings-page-hooks-error-message")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /delete|remove/i })).not.toBeInTheDocument();
  });

  it("Should exclude retired hooks from the On filter and include them in Off and All", () => {
    render(
      <HooksSection
        canMutate
        catalogHooks={CATALOG_RETIRED}
        hookError={null}
        hooks={[LIVE_HOOK]}
        onToggle={vi.fn()}
        pendingHookName={null}
      />
    );

    fireEvent.click(screen.getByTestId("settings-page-hooks-filter-on"));
    expect(screen.getByTestId("settings-page-hooks-row-audit-log")).toBeInTheDocument();
    expect(
      screen.queryByTestId("settings-page-hooks-row-notify-on-finish")
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("settings-page-hooks-filter-off"));
    expect(screen.queryByTestId("settings-page-hooks-row-audit-log")).not.toBeInTheDocument();
    expect(screen.getByTestId("settings-page-hooks-row-notify-on-finish")).toBeInTheDocument();
  });
});
