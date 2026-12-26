// Suite: Settings Hooks section retired-state rendering (S10).
// Invariant: retired hooks from HookCatalogPayload or saved config stay listed, disabled, and
// preserved without delete pressure or whole-page error styling, naming replacements and calling
// out task.run.pre_claim safety hooks clearly.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { createDeferred } from "@/test/event-recorder";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { defaultProfileFixture, marketingProfileFixture } from "@/systems/profiles/mocks";
import type { HookCatalogEntry, SettingsHookEntry } from "@/systems/settings";
import { projectHookFixture } from "@/systems/settings/mocks/project-declaration-fixtures";
import { setActiveWorkspaceId } from "@/systems/workspace";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks";

import { HooksSection } from "../-hooks-section";
import { ProjectApprovals } from "../-project-approvals";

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

describe("Project hook review", () => {
  const server = setupServer(
    http.get("*/api/workspaces", () =>
      HttpResponse.json({
        workspaces: ["ws-a", "ws-b"].map(id => ({
          ...primaryWorkspaceFixture,
          id,
          name: id,
          root_dir: "/projects/" + id,
        })),
      })
    ),
    http.get("*/api/profiles", () =>
      HttpResponse.json([defaultProfileFixture, { ...marketingProfileFixture, name: "work" }])
    ),
    http.get("*/api/profiles/selection", () =>
      HttpResponse.json([{ scope: "global", profile: "work" }])
    )
  );
  const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  function renderReview() {
    return render(
      <QueryClientProvider client={cache}>
        <ComputerScopeContext value={LOCAL_COMPUTER_ID}>
          <ProjectApprovals
            openAll={vi.fn()}
            fallback={
              <HooksSection
                canMutate
                hooks={[]}
                hookError={null}
                onToggle={vi.fn()}
                pendingHookName={null}
              />
            }
          />
        </ComputerScopeContext>
      </QueryClientProvider>
    );
  }

  beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
  afterAll(() => server.close());
  beforeEach(() => {
    setActiveWorkspaceId("ws-a");
    setProfileView({ kind: "profile", profile: "work" });
  });
  afterEach(() => {
    cleanup();
    cache.clear();
    server.resetHandlers();
    resetProfileViews();
    setActiveWorkspaceId(null);
  });

  it("keeps the hook guidance and docs until a successful review lists a project hook", async () => {
    const user = userEvent.setup();
    const pending = createDeferred<void>();
    const path = "*/api/settings/project-declarations";
    server.use(
      http.get(path, async () => {
        await pending.promise;
        return HttpResponse.json({ error: "Unavailable" }, { status: 403 });
      })
    );
    renderReview();
    const docs = () => screen.getByRole("link", { name: "Read the docs" });
    try {
      expect(await screen.findByText(/Loading project approvals/)).toBeVisible();
      expect(screen.getByText("No hooks yet")).toBeVisible();
      expect(docs()).toHaveAttribute("href", "https://compozy.com/docs/hooks");
    } finally {
      pending.resolve();
    }
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(docs()).toBeVisible();

    server.use(http.get(path, () => HttpResponse.json({ declarations: [projectHookFixture] })));
    await user.click(screen.getByRole("button", { name: /^Retry\b/ }));
    expect(await screen.findByText(/bun run typecheck/)).toBeVisible();
    expect(screen.queryByTestId("settings-page-hooks-empty")).toBeNull();
  });

  it("uses the displayed digest, refreshes a conflict and revokes only the selected hook", async () => {
    const user = userEvent.setup();
    const requests: unknown[] = [];
    const reads: Record<string, string>[] = [];
    let declaration = projectHookFixture;
    const path = "*/api/settings/project-declarations";
    server.use(
      http.get(path, ({ request }) => {
        const params = new URL(request.url).searchParams;
        reads.push(Object.fromEntries(params));
        if (params.get("workspace_id") !== "ws-a" || params.get("profile") !== "work")
          return HttpResponse.json({ declarations: [] });
        return HttpResponse.json({ declarations: [declaration] });
      }),
      http.put(path + "/hook-build/approval", async ({ request }) => {
        requests.push(await request.json());
        if (requests.length === 1) {
          declaration = {
            ...declaration,
            digest: "new",
            details: [{ field: "command", value: "bun run check" }],
          };
          return HttpResponse.json(
            { error: "Changed", code: "project_declaration_changed" },
            { status: 409 }
          );
        }
        declaration = { ...declaration, state: "approved", active: true };
        return HttpResponse.json({ declaration });
      }),
      http.delete(path + "/hook-build/approval", ({ request }) => {
        requests.push(Object.fromEntries(new URL(request.url).searchParams));
        declaration = { ...declaration, state: "waiting", active: false };
        return HttpResponse.json({ declaration });
      })
    );
    renderReview();
    expect(await screen.findByText(/bun run typecheck/)).toBeVisible();
    expect(screen.getByText(".compozy/config.toml")).toBeVisible();
    const allow = screen.getByRole("button", { name: /Allow.*check-types/i });
    allow.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("alert")).toHaveTextContent("The declaration changed");
    expect(await screen.findByText(/bun run check/)).toBeVisible();
    await user.click(screen.getByRole("button", { name: /Allow.*check-types/i }));
    await user.click(await screen.findByRole("button", { name: /Revoke.*check-types/i }));
    expect(await screen.findByText("Waiting for approval")).toBeVisible();
    const scope = { workspace_id: "ws-a", profile: "work" };
    expect(requests).toEqual([
      { ...scope, digest: "build-v1" },
      { ...scope, digest: "new" },
      scope,
    ]);
    expect(reads).toContainEqual(scope);
    act(() => setActiveWorkspaceId("ws-b"));
    await waitFor(() => expect(reads).toContainEqual({ workspace_id: "ws-b", profile: "work" }));
    await waitFor(() => expect(screen.queryByTestId("project-approvals")).toBeNull());
  });

  it("shows the waiting state and keyboard action in Portuguese", async () => {
    const prev = getLocalePreference();
    try {
      setLocalePreference("pt-BR");
      server.use(
        http.get("*/api/settings/project-declarations", () =>
          HttpResponse.json({ declarations: [projectHookFixture] })
        )
      );
      renderReview();
      expect(await screen.findByText("Aguardando aprovação")).toBeVisible();
      expect(screen.getByRole("button", { name: /Permitir.*check-types/i })).toBeEnabled();
    } finally {
      cleanup();
      setLocalePreference(prev);
    }
  });
});
