// Suite: ComputerDetailsPanel live tabs and placement (S8 / U7)
// Invariant: renders right-docked at top-0 in pane mode, shows 4-hop diagnosis + Retry + Copy,
// routes with mismatch removal, admin vs read-only permissions, and conditional Update tab only
// when incompatible. The header shows the machine and its model. The Status tab reports passed
// checks only while the connection is open. Its Projects group offers only projects that the
// computer lacks and that this device can add, and keeps the result of each action (UT-040).
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { takePendingTerminalCommand } from "@/systems/terminal/parts";

import { createDeferred } from "@/test/event-recorder";

import { useComputerProviders } from "../../hooks/use-computer-providers";
import { ComputerDetailsPanel } from "../computer-details-panel";
import { ComputerProjects } from "../computer-projects";
import {
  DETAILS_DEVBOX,
  DETAILS_GPU_VM,
  DETAILS_INCOMPATIBLE_MANUAL,
  DETAILS_WORKSTATION,
} from "../../mocks/remote-computers-fixtures-lane-b";
import type { ComputerFixture } from "../../lib/remote-computers-types";

const panelDefaults = { liveUpdateSteps: [], onSignInProvider: vi.fn() };

function connectionCheckText(computer: ComputerFixture, locale: "en" | "pt-BR" = "en"): string {
  const view = render(
    <LocaleProvider locale={locale}>
      <ComputerDetailsPanel {...panelDefaults} computer={computer} open placement="pane" />
    </LocaleProvider>
  );
  const text = screen.getByTestId("computer-details-connection-check").textContent ?? "";
  view.unmount();
  return text;
}

describe("ComputerDetailsPanel", () => {
  it("hides Update tab for healthy computers and renders pane placement at top-0", () => {
    render(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={DETAILS_DEVBOX}
        open
        placement="pane"
        showRouteReorder={false}
      />
    );

    const panel = screen.getByLabelText("devbox details");
    expect(panel.className).toContain("top-0");
    expect(screen.getByRole("tab", { name: "Status" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /Routes/i })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Permissions" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Providers" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /Update/i })).not.toBeInTheDocument();
  });

  it("shows the machine and its model in each language", async () => {
    const studio: ComputerFixture = {
      ...DETAILS_DEVBOX,
      name: "studio",
      iconKind: "mac-studio",
      deviceKind: "mac-studio",
      model: "Mac Studio",
    };
    const details = (computer: ComputerFixture, locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <ComputerDetailsPanel {...panelDefaults} computer={computer} open placement="pane" />
      </LocaleProvider>
    );
    const view = render(details(studio, "en"));
    expect(view.container.querySelector('[data-device="mac-studio"]')).toBeInTheDocument();
    expect(screen.getByText(/^Mac Studio · CompozyOS/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "About" }));
    expect(await screen.findByText("Model")).toBeInTheDocument();
    view.rerender(details(studio, "pt-BR"));
    expect(screen.getByText("Modelo")).toBeInTheDocument();

    // The name says the model, so the header does not repeat it.
    view.rerender(details({ ...studio, name: "mac-studio-2" }, "en"));
    expect(screen.queryByText(/^Mac Studio · /)).not.toBeInTheDocument();

    const older: ComputerFixture = {
      ...studio,
      iconKind: "linux",
      deviceKind: undefined,
      model: undefined,
    };
    view.rerender(details(older, "en"));
    expect(view.container.querySelector("[data-device]")).not.toBeInTheDocument();
    expect(screen.queryByText("Model")).not.toBeInTheDocument();
  });

  it("renders 4-hop diagnosis and removes mismatched learned routes via live callback", () => {
    const onRetry = vi.fn();
    const onRemoveRoute = vi.fn();

    render(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={DETAILS_WORKSTATION}
        onRemoveRoute={onRemoveRoute}
        onRetryConnection={onRetry}
        open
        placement="pane"
        showRouteReorder={false}
      />
    );

    expect(screen.getByTestId("computer-details-diagnosis-steps")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Retry now/i }));
    expect(onRetry).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("tab", { name: /Routes/i }));
    expect(screen.getByText("Different computer at this address")).toBeInTheDocument();
    const removeButtons = screen.getAllByRole("button", { name: /^Remove$/i });
    fireEvent.click(removeButtons[0]!);
    expect(onRemoveRoute).toHaveBeenCalledTimes(1);
  });

  it("reports passed checks only for a computer with an open connection", () => {
    const connected = connectionCheckText(DETAILS_DEVBOX);
    expect(connected).toContain("All 4 checks passed");
    expect(connected).not.toMatch(/\bago\b/);

    const connecting = connectionCheckText({
      ...DETAILS_DEVBOX,
      status: "connecting",
      routeInUse: null,
    });
    expect(connecting).toContain("Compozy Cloud");
    expect(connecting).not.toMatch(/passed|verified|healthy|signed in/i);

    const off: ComputerFixture = { ...DETAILS_DEVBOX, status: "disabled", routeInUse: null };
    expect(connectionCheckText(off)).toContain(
      "devbox is turned off. CompozyOS doesn't check its connection."
    );
    expect(connectionCheckText(off)).not.toMatch(/passed|verified/i);
    expect(connectionCheckText(off, "pt-BR")).toContain(
      "devbox está desativado. O CompozyOS não verifica a conexão dele."
    );
  });

  it("edits each browser permission independently", () => {
    const onToggleScope = vi.fn();
    const showPermissions = (locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <ComputerDetailsPanel
          {...panelDefaults}
          computer={{ ...DETAILS_DEVBOX, scopes: ["browsers:read"] }}
          editablePermissions
          initialTab="permissions"
          onToggleScope={onToggleScope}
          open
          placement="pane"
        />
      </LocaleProvider>
    );
    const view = render(showPermissions("en"));
    expect(screen.getByRole("switch", { name: /View browser pages/ })).toBeChecked();
    const operate = screen.getByRole("switch", { name: /Control the browser/ });
    expect(operate).not.toBeChecked();
    fireEvent.click(operate);
    expect(onToggleScope).toHaveBeenCalledWith("browsers:operate", true);
    view.rerender(showPermissions("pt-BR"));
    expect(screen.getByRole("switch", { name: /Ver páginas do navegador/ })).toBeChecked();
    expect(screen.getByRole("switch", { name: /Controlar o navegador/ })).not.toBeChecked();
    expect(screen.getByText("Abrir páginas e interagir com elas")).toBeVisible();
  });

  it("counts one granted permission in the singular", () => {
    const computer: ComputerFixture = { ...DETAILS_DEVBOX, scopes: ["sessions:operate"] };
    expect(connectionCheckText(computer)).toMatch(/Signed in with 1 granted permission$/);
    expect(connectionCheckText(computer, "pt-BR")).toMatch(/Login com 1 permissão concedida$/);
  });

  it("says that the diagnostics copy failed when the browser refuses it", async () => {
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    const success = vi.spyOn(toast, "success");
    const failure = vi.spyOn(toast, "error");
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: vi.fn().mockRejectedValue(new Error("denied")) },
    });
    try {
      render(
        <ComputerDetailsPanel
          {...panelDefaults}
          computer={DETAILS_WORKSTATION}
          open
          placement="pane"
        />
      );
      fireEvent.click(screen.getByRole("button", { name: "Copy diagnostics" }));

      await waitFor(() => expect(failure).toHaveBeenCalledWith("Couldn't copy the diagnostics."));
      expect(success).not.toHaveBeenCalled();
    } finally {
      if (original) Object.defineProperty(navigator, "clipboard", original);
      else Reflect.deleteProperty(navigator, "clipboard");
      success.mockRestore();
      failure.mockRestore();
    }
  });

  it("shows Update tab when incompatible and supports SSH live update and manual compozy update", () => {
    const onStartUpdate = vi.fn();
    const { rerender } = render(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={DETAILS_GPU_VM}
        initialTab="update"
        liveUpdateState="idle"
        onStartUpdate={onStartUpdate}
        open
        placement="pane"
      />
    );

    expect(screen.getByRole("tab", { name: /Update/i })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Update gpu-vm/i }));
    expect(onStartUpdate).toHaveBeenCalledTimes(1);

    rerender(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={DETAILS_GPU_VM}
        initialTab="update"
        liveUpdateState="running"
        liveUpdateSteps={[{ id: "install", title: "Install build 912", status: "running" }]}
        open
        placement="pane"
      />
    );
    expect(screen.getByText("Install build 912")).toBeInTheDocument();

    rerender(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={DETAILS_GPU_VM}
        initialTab="update"
        liveUpdateState="provenance_failed"
        open
        placement="pane"
      />
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Check that this CompozyOS app can reach");
    expect(screen.getByRole("link", { name: "CompozyOS releases on GitHub" })).toHaveAttribute(
      "href",
      "https://github.com/compozy/compozy/releases"
    );

    const onCheckVersion = vi.fn();
    rerender(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={DETAILS_INCOMPATIBLE_MANUAL}
        initialTab="update"
        onCheckVersion={onCheckVersion}
        open
        placement="pane"
      />
    );
    expect(screen.getByText("compozy update")).toBeInTheDocument();
    expect(
      screen.getByText(/One-click updates work only for computers added over SSH/)
    ).toHaveTextContent("Run this command on gpu-vm instead:");
    fireEvent.click(screen.getByRole("button", { name: /Check version again/i }));
    expect(onCheckVersion).toHaveBeenCalledTimes(1);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  // UT-091 (remote-computers US-013): Providers tab reads `/c/{id}/api/providers` and clicking
  // `Sign in on devbox` opens a terminal on `cmp_7f3k2q9x` running `claude login`.
  it("loads live provider state and launches claude login on devbox from Providers tab (UT-091)", async () => {
    const DEVBOX_ID = "cmp_7f3k2q9x";
    const calls: { method: string; url: string }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const request = input instanceof Request ? input : new Request(String(input), init);
        const url = new URL(request.url);
        calls.push({ method: request.method, url: url.pathname });
        if (url.pathname === `/c/${DEVBOX_ID}/api/providers`) {
          return Response.json({
            providers: [
              {
                name: "claude",
                display_name: "Claude",
                enabled: true,
                auth_status: {
                  state: "needs_login",
                  message: "Sign in required",
                  login: { executable: "claude", configured: true, presence: "present" },
                },
              },
              {
                name: "codex",
                display_name: "Codex",
                enabled: true,
                auth_status: {
                  state: "authenticated",
                  message: "dev@example.com",
                  login: { executable: "codex", configured: true, presence: "present" },
                },
              },
            ],
          });
        }
        if (
          request.method === "POST" &&
          url.pathname === `/c/${DEVBOX_ID}/api/workspaces/%40user/terminals`
        ) {
          return Response.json({
            terminal: {
              id: "term_login_1",
              workspace_id: "@user",
              profile_id: "prof_default",
              profile_name: "default",
              title: "Claude sign-in",
              shell: "/bin/bash",
              cwd: "/home/dev",
              mode: "pty",
              state: "running",
              viewers: 0,
              bound_run: null,
              capabilities: { interactive: true },
              created_at: "2026-11-24T10:00:00Z",
            },
          });
        }
        return new Response("not found", { status: 404 });
      })
    );

    const userOpen = vi.fn(async () => ({
      accepted: true,
      completion: Promise.resolve(true),
      windowId: "win-term-1",
    }));
    const shell = {
      coordinator: { userOpen },
      manager: { getState: () => ({ windows: {}, focusedId: null }) },
    } as unknown as OsShellHandle;
    const devbox = { ...DETAILS_DEVBOX, id: DEVBOX_ID, name: "devbox", providers: [] };

    function LiveProvidersHarness() {
      const live = useComputerProviders(devbox, {
        openTerminalWindow: spec => shell.coordinator.userOpen(spec),
      });
      return (
        <ComputerDetailsPanel
          {...panelDefaults}
          computer={{ ...devbox, providers: live.providers }}
          initialTab="providers"
          onRetryProviders={live.refetch}
          onSignInProvider={(provider, command) => {
            void live.signInProvider(provider, command);
          }}
          open
          placement="pane"
          providersError={live.error}
          providersLoading={live.isLoading}
          signingInProviderId={live.signingInProviderId}
        />
      );
    }

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <OsShellContext value={shell}>
          <LiveProvidersHarness />
        </OsShellContext>
      </QueryClientProvider>
    );

    const signInButton = await screen.findByRole("button", { name: "Sign in on devbox" });
    const claudeRow = signInButton.closest('[data-provider-id="claude"]');
    expect(claudeRow).not.toBeNull();
    expect(claudeRow).toHaveTextContent("Claude");
    expect(claudeRow).toHaveTextContent("Signed out");

    fireEvent.click(signInButton);

    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledWith(
        expect.objectContaining({
          app: "terminal",
          instanceKey: "term_login_1",
          route: expect.objectContaining({
            pathname: "/terminal/term_login_1",
            search: expect.objectContaining({ computer: DEVBOX_ID, workspace: "@user" }),
          }),
        })
      )
    );
    expect(calls).toContainEqual({
      method: "POST",
      url: `/c/${DEVBOX_ID}/api/workspaces/%40user/terminals`,
    });
    expect(takePendingTerminalCommand(DEVBOX_ID, "term_login_1")).toBe("claude login");
  });

  it("hides Sign in on <name> when terminal:operate is missing", () => {
    const devboxWithoutTerminal = {
      ...DETAILS_DEVBOX,
      scopes: ["sessions:operate", "files:read"] as const,
      providers: [{ id: "claude", name: "Claude", status: "signed_out" as const }],
    };
    render(
      <ComputerDetailsPanel
        {...panelDefaults}
        computer={devboxWithoutTerminal}
        initialTab="providers"
        open
        placement="pane"
      />
    );
    expect(screen.queryByRole("button", { name: /Sign in on devbox/i })).toBeNull();
    expect(
      screen.getByText(/Turn on Terminals permission on devbox to sign in remotely/i)
    ).toBeInTheDocument();
  });
});

describe("ComputerDetailsPanel — Projects (UT-040)", () => {
  afterEach(() => vi.unstubAllGlobals());

  const STOREFRONT = { id: "ws_store", name: "storefront", repository_key: "acme/storefront" };
  const BILLING = { id: "ws_billing", name: "billing", repository_key: "acme/billing" };
  const SCRATCH = { id: "ws_scratch", name: "scratch" };
  const ADDED = {
    computer_id: DETAILS_DEVBOX.id,
    name: "devbox",
    workspace_id: "ws_remote",
    path: "/home/dev/Code/storefront",
    created: true,
    preference: 50,
    missing: [],
  };

  /** Answers the project lists of both computers and the add requests in order. */
  function stubDaemon({
    local = [STOREFRONT, BILLING, SCRATCH],
    remote = [BILLING],
    answers = [],
  }: {
    local?: unknown[];
    remote?: unknown[];
    answers?: (() => Response | Promise<Response>)[];
  } = {}) {
    const requests: { method: string; path: string; body: unknown }[] = [];
    const queue = [...answers];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const request = input instanceof Request ? input : new Request(String(input), init);
        const { pathname } = new URL(request.url);
        const body = request.method === "POST" ? await request.json() : null;
        requests.push({ method: request.method, path: pathname, body });
        if (pathname === "/api/workspaces") {
          return Response.json({ workspaces: local });
        }
        if (pathname === `/c/${DETAILS_DEVBOX.id}/api/workspaces`) {
          return Response.json({ workspaces: remote });
        }
        return queue.shift()?.() ?? new Response("not found", { status: 404 });
      })
    );
    return requests;
  }

  function renderProjects(computer: ComputerFixture = ADDABLE, locale: "en" | "pt-BR" = "en") {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <LocaleProvider locale={locale}>
        <QueryClientProvider client={client}>
          <ComputerDetailsPanel
            {...panelDefaults}
            computer={computer}
            open
            placement="pane"
            projectsContent={<ComputerProjects computer={computer} />}
          />
        </QueryClientProvider>
      </LocaleProvider>
    );
  }

  const ADDABLE: ComputerFixture = {
    ...DETAILS_DEVBOX,
    name: "devbox",
    enabled: true,
    status: "connected",
    scopes: ["settings:write", "files:write"],
    loadBalancingWeight: 50,
  };

  it("offers only the projects that the computer does not have", async () => {
    stubDaemon();
    renderProjects();

    const missing = await screen.findByTestId("computer-project-ws_store");
    expect(within(missing).getByRole("button", { name: /^Add project/ })).toBeEnabled();
    expect(screen.queryByTestId("computer-project-ws_billing")).not.toBeInTheDocument();

    const withoutOrigin = screen.getByTestId("computer-project-ws_scratch");
    expect(withoutOrigin).toHaveTextContent("No origin");
    expect(within(withoutOrigin).queryByRole("button")).not.toBeInTheDocument();
  });

  it("shows the failure, adds the project on a new attempt, and says what is missing", async () => {
    const clone = createDeferred<Response>();
    const requests = stubDaemon({
      answers: [
        () =>
          Response.json(
            {
              error: "devbox could not clone storefront: Permission denied.",
              code: "clone_denied",
            },
            { status: 502 }
          ),
        () => clone.promise,
      ],
    });
    renderProjects({ ...ADDABLE, loadBalancingWeight: 0 });

    const row = await screen.findByTestId("computer-project-ws_store");
    fireEvent.click(within(row).getByRole("button", { name: /^Add project/ }));
    expect(await within(row).findByRole("alert")).toHaveTextContent(
      "devbox could not clone storefront: Permission denied."
    );

    fireEvent.click(within(row).getByRole("button", { name: /^Try again/ }));
    expect(await within(row).findByText("Adding project…")).toBeInTheDocument();
    expect(within(row).queryByRole("button")).not.toBeInTheDocument();
    expect(within(row).queryByRole("alert")).not.toBeInTheDocument();

    clone.resolve(
      Response.json(
        { ...ADDED, missing: [{ state: "provider_unavailable", name: "claude" }] },
        { status: 201 }
      )
    );
    expect(await within(row).findByText("Added at /home/dev/Code/storefront.")).toBeVisible();
    expect(row).toHaveTextContent("claude is not signed in on devbox.");
    expect(row).toHaveTextContent("Auto does not use this computer.");
    expect(requests.filter(request => request.method === "POST")).toEqual(
      Array.from({ length: 2 }, () => ({
        method: "POST",
        path: `/api/computers/${DETAILS_DEVBOX.id}/projects`,
        body: { workspace_id: "ws_store" },
      }))
    );
  });

  it.each([
    [{ created: true, missing: [] }, ["Added at", "Ready for work."]],
    [{ created: false, missing: [] }, ["Already there at", "Ready for work."]],
    [
      { created: null, missing: null },
      ["On devbox at", "Update CompozyOS on devbox to see what is missing."],
    ],
  ])("reads the result %o", async (result, texts) => {
    stubDaemon({ answers: [() => Response.json({ ...ADDED, ...result })] });
    renderProjects();

    const row = await screen.findByTestId("computer-project-ws_store");
    fireEvent.click(within(row).getByRole("button", { name: /^Add project/ }));
    for (const text of texts) await waitFor(() => expect(row).toHaveTextContent(text));
    expect(row).not.toHaveTextContent("Auto does not use this computer.");
  });

  // The clone worked and the daemon could not read what is missing: the new list has the project.
  it.each([
    {
      locale: "en" as const,
      message: "The project exists. Try again to see what is missing.",
      add: /^Add project/,
      retry: /^Try again/,
      result: ["Already there at /home/dev/Code/storefront.", "Ready for work."],
    },
    {
      locale: "pt-BR" as const,
      message: "O projeto já existe. Tente novamente para ver o que falta.",
      add: /^Adicionar projeto/,
      retry: /^Tentar de novo/,
      result: ["Já está lá, em /home/dev/Code/storefront.", "Pronto para trabalhar."],
    },
  ])(
    "keeps the failed action after the computer lists the project ($locale)",
    async ({ locale, message, add, retry, result }) => {
      const remote = [BILLING];
      const requests = stubDaemon({
        remote,
        answers: [
          () => {
            remote.push(STOREFRONT);
            return Response.json(
              { error: message, code: "computer_request_failed" },
              { status: 502 }
            );
          },
          () => Response.json({ ...ADDED, created: false }),
        ],
      });
      renderProjects(ADDABLE, locale);

      const row = await screen.findByTestId("computer-project-ws_store");
      fireEvent.click(within(row).getByRole("button", { name: add }));
      expect(await within(row).findByRole("alert")).toHaveTextContent(message);
      const remoteReads = requests.filter(({ path }) => path.startsWith("/c/"));
      expect(remoteReads).toHaveLength(2);
      expect(row).toBeInTheDocument();

      fireEvent.click(within(row).getByRole("button", { name: retry }));
      for (const text of result) await waitFor(() => expect(row).toHaveTextContent(text));
      expect(within(row).queryByRole("alert")).not.toBeInTheDocument();
      expect(within(row).queryByRole("button")).not.toBeInTheDocument();
    }
  );

  it("says when the computer has all projects", async () => {
    stubDaemon({ local: [STOREFRONT, BILLING], remote: [STOREFRONT, BILLING] });
    renderProjects();
    expect(
      await screen.findByText("devbox has all projects of this computer.")
    ).toBeInTheDocument();
  });

  it.each([
    ["offline", { ...ADDABLE, status: "offline" as const }],
    ["without settings:write", { ...ADDABLE, scopes: ["files:write" as const] }],
    ["without files:write", { ...ADDABLE, scopes: ["settings:write" as const] }],
  ])("has no group for a computer that is %s", (_case, computer) => {
    const requests = stubDaemon();
    renderProjects(computer);
    expect(screen.queryByTestId("computer-details-projects")).not.toBeInTheDocument();
    expect(requests).toEqual([]);
  });
});
