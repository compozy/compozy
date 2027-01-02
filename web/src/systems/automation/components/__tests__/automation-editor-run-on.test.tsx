// Suite: Automation job editor Run on target selection and save routing (UT-094)
// Invariant: Automation job editor omits Auto in Run on, and saving a job with devbox selected
//            posts to apiClientFor("cmp_7f3k2q9x") /api/automation/jobs. A secret and a
//            confirmation of a tool never go from one computer to another one.
// Boundary IN: useAutomationComputerStep, WhereSection, CheckFirstSection, useAutomationForm,
//              useAutomationEditor, useCreateAutomationJob, the Vault adapter and apiClientFor.
// Boundary OUT: Remote daemon scheduler execution (covered by Go IT-046).

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { useState, type ReactNode } from "react";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import * as apiClientModule from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
import * as computersApi from "@/systems/computers/adapters/computers-api";
import * as profileHooks from "@/systems/profiles";
import * as settingsSectionsApi from "@/systems/settings/adapters/settings-sections-api";
import { CheckFirstSection } from "../automation-form/check-first/check-first-section";
import { ScheduleStart } from "../automation-form/starts/schedule-start";
import { WhereSection } from "../automation-form/where-section";
import { useCreateAutomationJob } from "../../hooks/use-automation-actions";
import { useAutomationComputerStep } from "../../hooks/use-automation-computer-step";
import { useAutomationEditor } from "../../hooks/use-automation-editor";
import { useAutomationForm } from "../../hooks/use-automation-form";
import {
  buildAutomationFormRequest,
  createAutomationFormDraft,
} from "../../lib/automation-form-draft";
import { automationJobFixtures } from "../../mocks/fixtures";

describe("Automation job editor Run on (UT-094)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("UT-094: Should omit Auto in Run on and post saved job to apiClientFor('cmp_7f3k2q9x') /api/automation/jobs", async () => {
    const user = userEvent.setup();
    vi.spyOn(computersApi, "fetchComputers").mockResolvedValue({
      local: { run_agents: true, load_balancing: false, load_balancing_weight: 50 },
      computers: [
        {
          account_id: "acct_1",
          id: "cmp_7f3k2q9x",
          name: "devbox",
          platform: "linux_x86_64",
          version: "0.8.0",
          protocol: { min: 1, max: 1 },
          status: "connected",
          enabled: true,
          plan_state: "ok",
          route_in_use: null,
          routes: [],
          scopes: ["sessions:operate"],
          load_balancing_weight: 50,
          diagnosis: null,
          added_at: "2026-04-01T00:00:00Z",
          last_connected_at: "2026-04-10T00:00:00Z",
        },
      ],
    });
    vi.spyOn(profileHooks, "useProfileReadScope").mockReturnValue({
      aggregate: false,
      destination: "default",
      params: { profile: "default" },
      ownerOf: () => ({ name: "default", color: "zinc", icon: "user" }),
    } as never);

    const postSpy = vi.fn().mockResolvedValue({
      data: {
        job: {
          id: "job_remote_1",
          name: "nightly-audit",
          profile_name: "default",
          scope: "global",
          agent_name: "general",
          prompt: "Run audit",
          schedule: { mode: "every", interval: "1h" },
          enabled: true,
          source: "dynamic",
          created_at: "2026-04-10T00:00:00Z",
          updated_at: "2026-04-10T00:00:00Z",
        },
      },
      error: undefined,
      response: new Response(null, { status: 201 }),
    });
    const apiClientForSpy = vi.spyOn(apiClientModule, "apiClientFor").mockReturnValue({
      POST: postSpy,
    } as never);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );

    function PickerHarness() {
      const [computerId, setComputerId] = useState<ComputerId>("local");
      return useAutomationComputerStep() ? (
        <WhereSection
          computerId={computerId}
          mode="create"
          number={2}
          onComputerChange={setComputerId}
          timeZone="UTC"
        />
      ) : null;
    }

    render(<PickerHarness />, { wrapper });

    const trigger = await screen.findByTestId("automation-run-on-picker");
    await user.click(trigger);

    // Jobs belong to one concrete computer — Auto must never be listed.
    expect(screen.queryByTestId("automation-run-on-picker-item-auto")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("automation-run-on-picker-item-cmp_7f3k2q9x"));
    expect(screen.getByTestId("automation-where-hint")).toHaveTextContent(
      "This job is saved on devbox and runs there, even when this app is closed."
    );

    const { result } = renderHook(() => useCreateAutomationJob(), { wrapper });
    const draft = createAutomationFormDraft(null, { computerId: "cmp_7f3k2q9x" });
    await act(async () => {
      await result.current.mutateAsync({
        name: "nightly-audit",
        agent_name: "general",
        prompt: "Run audit",
        scope: "global",
        schedule: draft.schedule,
        computerId: "cmp_7f3k2q9x",
      });
    });

    expect(apiClientForSpy).toHaveBeenCalledWith("cmp_7f3k2q9x");
    expect(postSpy).toHaveBeenCalledWith(
      "/api/automation/jobs",
      expect.objectContaining({
        body: expect.objectContaining({ name: "nightly-audit" }),
      })
    );
  });

  it("omits Auto even when load balancing is enabled, omits This computer when local execution is off, and shows target computer host timezone beside schedule time", async () => {
    const user = userEvent.setup();
    vi.spyOn(computersApi, "fetchComputers").mockResolvedValue({
      local: { run_agents: false, load_balancing: true, load_balancing_weight: 50 },
      computers: [
        {
          account_id: "acct_1",
          id: "cmp_7f3k2q9x",
          name: "devbox",
          platform: "linux_x86_64",
          version: "0.8.0",
          protocol: { min: 1, max: 1 },
          status: "connected",
          enabled: true,
          plan_state: "ok",
          route_in_use: null,
          routes: [],
          scopes: ["sessions:operate"],
          load_balancing_weight: 50,
          diagnosis: null,
          added_at: "2026-04-01T00:00:00Z",
          last_connected_at: "2026-04-10T00:00:00Z",
        },
      ],
    });
    vi.spyOn(settingsSectionsApi, "getSettingsAutomation").mockResolvedValue({
      config: { enabled: true, timezone: "", max_concurrent_jobs: 1 },
      runtime: { host_timezone: "America/Sao_Paulo" },
    } as never);
    vi.spyOn(profileHooks, "useProfileReadScope").mockReturnValue({
      aggregate: false,
      destination: "default",
      params: { profile: "default" },
      ownerOf: () => ({ name: "default", color: "zinc", icon: "user" }),
    } as never);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );

    function ScheduleHarness() {
      const [draft, setDraft] = useState(() =>
        createAutomationFormDraft(null, { computerId: "cmp_7f3k2q9x" })
      );
      const form = useAutomationForm({
        draft,
        isPending: false,
        mode: "create",
        onChange: setDraft,
        onSubmit: vi.fn(),
      });
      const hasComputerStep = useAutomationComputerStep();
      return (
        <>
          {hasComputerStep ? (
            <WhereSection
              computerId={draft.computerId}
              mode="create"
              number={2}
              onComputerChange={form.onComputerChange}
              timeZone={form.timeZone}
            />
          ) : null}
          <ScheduleStart draft={draft} form={form} />
        </>
      );
    }

    render(<ScheduleHarness />, { wrapper });

    const trigger = await screen.findByTestId("automation-run-on-picker");
    expect(await screen.findByTestId("automation-schedule-timezone")).toHaveTextContent(
      "· America/Sao_Paulo"
    );

    await user.click(trigger);
    expect(screen.queryByTestId("automation-run-on-picker-item-auto")).not.toBeInTheDocument();
    expect(screen.queryByTestId("automation-run-on-picker-item-local")).not.toBeInTheDocument();
  });
});

describe("A check after a change of the computer (US-012)", () => {
  const DEVBOX = "cmp_7f3k2q9x";
  const SECRET = "vault:automation/orders-key";
  const ADDRESS = "https://status.example.com/orders";
  const posts: { url: string; body: Record<string, unknown> }[] = [];
  const vaultReads: string[] = [];
  const server = setupServer(
    http.get("*/api/vault/secrets", ({ request }) => {
      vaultReads.push(request.url);
      return HttpResponse.json({
        secrets: [
          {
            ref: SECRET,
            namespace: "automation",
            kind: "secret",
            created_at: "2026-04-01T00:00:00Z",
            updated_at: "2026-04-01T00:00:00Z",
          },
        ],
      });
    }),
    http.post("*/automation/jobs", async ({ request }) => {
      posts.push({ url: request.url, body: (await request.json()) as Record<string, unknown> });
      return HttpResponse.json({ job: automationJobFixtures[0] }, { status: 201 });
    }),
    http.all("*/api/*", () => HttpResponse.json({ error: "not found" }, { status: 404 }))
  );

  function computersWith(runAgents: boolean) {
    return {
      local: { run_agents: runAgents, load_balancing: false, load_balancing_weight: 50 },
      computers: [
        {
          account_id: "acct_1",
          id: DEVBOX,
          name: "devbox",
          platform: "linux_x86_64",
          version: "0.8.0",
          protocol: { min: 1, max: 1 },
          status: "connected" as const,
          enabled: true,
          plan_state: "ok" as const,
          route_in_use: null,
          routes: [],
          scopes: ["sessions:operate"],
          load_balancing_weight: 50,
          diagnosis: null,
          added_at: "2026-04-01T00:00:00Z",
          last_connected_at: "2026-04-10T00:00:00Z",
        },
      ],
    };
  }

  function setup() {
    const computers = vi
      .spyOn(computersApi, "fetchComputers")
      .mockResolvedValue(computersWith(true) as never);
    vi.spyOn(settingsSectionsApi, "getSettingsAutomation").mockResolvedValue({
      config: { enabled: true, timezone: "UTC", max_concurrent_jobs: 1 },
      runtime: { host_timezone: "UTC" },
    } as never);
    vi.spyOn(profileHooks, "useProfileReadScope").mockReturnValue({
      aggregate: false,
      destination: "default",
      params: { profile: "default" },
      ownerOf: () => ({ name: "default", color: "zinc", icon: "user" }),
    } as never);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
    return { computers, queryClient, wrapper };
  }

  beforeAll(() => server.listen({ onUnhandledRequest: "error" }));
  beforeEach(() => {
    posts.length = 0;
    vaultReads.length = 0;
  });
  afterEach(() => {
    server.resetHandlers();
    vi.restoreAllMocks();
  });
  afterAll(() => server.close());

  it("Should clear the secret and the confirmation of each kind, and keep the other fields", async () => {
    const user = userEvent.setup();
    const { wrapper } = setup();

    function CheckHarness() {
      const [draft, setDraft] = useState(() => createAutomationFormDraft("ws_test"));
      const form = useAutomationForm({
        draft,
        isPending: false,
        mode: "create",
        onChange: setDraft,
        onSubmit: vi.fn(),
      });
      const hasComputerStep = useAutomationComputerStep();
      return (
        <>
          {hasComputerStep ? (
            <WhereSection
              computerId={draft.computerId}
              mode="create"
              number={2}
              onComputerChange={form.onComputerChange}
              timeZone={form.timeZone}
            />
          ) : null}
          <CheckFirstSection draft={draft} form={form} number={3} />
          <output data-testid="saved-check">
            {JSON.stringify(buildAutomationFormRequest(draft).create)}
          </output>
        </>
      );
    }
    render(<CheckHarness />, { wrapper });
    const saved = () =>
      JSON.parse(screen.getByTestId("saved-check").textContent ?? "{}") as Record<string, unknown>;
    const runOn = async (id: string) => {
      await user.click(await screen.findByTestId("automation-run-on-picker"));
      await user.click(screen.getByTestId(`automation-run-on-picker-item-${id}`));
    };
    const secret = () => screen.getByTestId("automation-check-secret");
    const secretGone =
      "The computer changed, so the secret was cleared. Each computer has its own secrets.";

    await user.click(screen.getByTestId("automation-check-http"));
    await user.type(screen.getByLabelText("Address"), ADDRESS);
    await within(secret()).findByRole("option", { name: "orders-key" });
    await user.selectOptions(secret(), SECRET);
    expect(saved().precheck).toEqual({ kind: "http", with: { url: ADDRESS, vault_ref: SECRET } });

    await user.click(screen.getByTestId("automation-check-mcp"));
    await user.type(screen.getByTestId("automation-check-tool"), "mcp__orders__list");
    await user.click(screen.getByTestId("automation-check-read-only"));
    expect(screen.getByTestId("automation-check-read-only")).toBeChecked();

    await runOn(DEVBOX);

    // The open kind, and the one that the person left, lost what belongs to the first computer.
    expect(screen.getByTestId("automation-check-read-only")).not.toBeChecked();
    expect(screen.getByTestId("automation-check-tool")).toHaveValue("mcp__orders__list");
    expect(screen.getByText(/Confirm again that the tool only reads there\.$/)).toBeVisible();
    await user.click(screen.getByTestId("automation-check-http"));
    expect(screen.getByLabelText("Address")).toHaveValue(ADDRESS);
    expect(secret()).toHaveValue("");
    expect(screen.getByText(secretGone)).toBeVisible();
    // The Vault list of this computer is in the cache, and it is not for the other computer.
    expect(within(secret()).getAllByRole("option")).toHaveLength(1);
    expect(saved().precheck).toEqual({ kind: "http", with: { url: ADDRESS } });
    expect(saved()).not.toHaveProperty("keptChecks");
    expect(saved()).not.toHaveProperty("clearedChecks");
    expect(vaultReads.filter(url => url.includes(DEVBOX))).toEqual([]);

    await runOn("local");
    expect(secret()).toHaveValue("");
    await within(secret()).findByRole("option", { name: "orders-key" });
    await user.selectOptions(secret(), SECRET);
    expect(screen.queryByText(secretGone)).not.toBeInTheDocument();
    expect(saved().precheck).toEqual({ kind: "http", with: { url: ADDRESS, vault_ref: SECRET } });
  });

  it("Should save without the secret when the job goes to another computer by itself", async () => {
    const { computers, queryClient, wrapper } = setup();
    const { result } = renderHook(() => useAutomationEditor({ activeWorkspaceId: null }), {
      wrapper,
    });
    act(() => result.current.openCreate());
    await waitFor(() => expect(computers).toHaveBeenCalled());
    const opened = result.current.editorDialogProps.editor;
    if (!opened) throw new Error("editor is closed");
    act(() =>
      opened.onChange({
        ...opened.draft,
        name: "late-orders",
        agent_name: "general",
        prompt: "Name each late order.",
        precheck: { kind: "http", with: { url: ADDRESS, vault_ref: SECRET } },
      })
    );

    // This computer no longer runs agents, so the job goes to the one that is connected.
    computers.mockResolvedValue(computersWith(false) as never);
    await act(async () => queryClient.invalidateQueries());
    await waitFor(() =>
      expect(result.current.editorDialogProps.editor?.draft.computerId).toBe(DEVBOX)
    );
    expect(result.current.editorDialogProps.editor?.draft).toMatchObject({
      clearedChecks: ["http"],
      precheck: { kind: "http", with: { url: ADDRESS } },
    });

    act(() => result.current.editorDialogProps.editor?.onSubmit());
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]?.url).toContain(DEVBOX);
    expect(posts[0]?.body.precheck).toEqual({ kind: "http", with: { url: ADDRESS } });
  });
});
