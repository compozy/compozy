import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
// Suite: SettingsPageState
// Invariant: every settings section loads as one polite status region over its own skeleton, never
// a spinner, and a failed load keeps its alert, its cause behind the details fold, and its retry.
// Owner: settings page loading and failure states. The desktop apps page adds its states here
// (UT-044): what the daemon and the shell report decides each notice, control and block.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { delay, http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { storyAgentNames, storyWorkspaceIds } from "@/storybook/fintech-scenario";
import { AgentIdentityProvider } from "@/systems/agent";
import { handlers as agentHandlers } from "@/systems/agent/mocks";
import {
  NativeAppsSettings,
  type NativeAppGrant,
  type NativeAppStatus,
} from "@/systems/native-apps";
import {
  nativeAppActivityFixture,
  nativeAppGrantFixtures,
  nativeAppStatusFixture,
  stoppedNativeAppRunFixture,
} from "@/systems/native-apps/mocks";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { handlers as workspaceHandlers } from "@/systems/workspace/mocks";
import { createMswFetch } from "@/test/msw-fetch";

import { SETTINGS_SECTIONS } from "../../lib/sections";
import {
  settingsGeneralSectionFixture,
  settingsRestartRequiredMutationFixture,
} from "../../mocks/fixtures";
import { SettingsPageState } from "../settings-page-state";

describe("SettingsPageState", () => {
  it("Should translate a mounted error without replacing its retry control or the original cause", () => {
    const preference = getLocalePreference();
    try {
      const onRetry = vi.fn();
      render(
        <SettingsPageState
          error={new Error("raw diagnostic")}
          onRetry={onRetry}
          slug="general"
          state="error"
        />
      );
      const retry = screen.getByRole("button", { name: "Try again" });
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Tentar de novo" })).toBe(retry);
      expect(screen.getByTestId("settings-page-general-error")).toHaveTextContent(
        "Não foi possível carregar Geral"
      );
      expect(screen.getByTestId("settings-page-general-error")).toHaveTextContent("raw diagnostic");
      fireEvent.click(retry);
      expect(onRetry).toHaveBeenCalledOnce();
    } finally {
      act(() => {
        setLocalePreference(preference);
      });
    }
  });

  it.each(SETTINGS_SECTIONS.map(section => [section.slug, section.label] as const))(
    "Should load %s as one status region over its skeleton",
    (slug, label) => {
      const { container } = render(<SettingsPageState slug={slug} state="loading" />);

      const region = screen.getByTestId(`settings-page-${slug}-loading`);
      expect(region).toHaveAttribute("role", "status");
      expect(region).toHaveAttribute("aria-busy", "true");
      expect(region).toHaveTextContent(`Loading ${label}`);
      // One region announces the whole area; the skeleton inside is decoration.
      expect(container.querySelectorAll('[role="status"]')).toHaveLength(1);
      expect(region.querySelector('[data-slot="skeleton"]')).not.toBeNull();
      expect(region.querySelector('[data-slot="block-loading"]')).toBeNull();
      expect(region.querySelector('[aria-hidden="true"] [data-slot="skeleton"]')).not.toBeNull();
    }
  );

  it("Should keep the failure alert, its cause fold and the retry", () => {
    const onRetry = vi.fn();
    render(
      <SettingsPageState
        error={new Error("daemon unreachable")}
        onRetry={onRetry}
        slug="general"
        state="error"
      />
    );

    const failure = screen.getByTestId("settings-page-general-error");
    expect(failure).toHaveTextContent("Couldn't load General");
    expect(failure).toHaveTextContent("daemon unreachable");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});

describe("The desktop apps page shows the real state", () => {
  const openPermission = vi.fn(async (_permission: string) => undefined);
  let enabled: boolean;
  let times: Record<string, string>;
  let refuseSave: boolean;
  let status: NativeAppStatus;
  let grants: Record<string, NativeAppGrant[]>;
  let statusCode: number;
  let writes: { method: string; query: Record<string, string>; body?: unknown }[];

  function write(method: string, request: Request, body?: unknown) {
    writes.push({ method, query: Object.fromEntries(new URL(request.url).searchParams), body });
  }

  function installShell(shell: object | undefined) {
    if (shell) window.compozyShell = shell as unknown as Window["compozyShell"];
    else delete window.compozyShell;
  }

  function renderPage() {
    const handlers = [
      http.get("*/api/settings/general", () =>
        HttpResponse.json({
          ...settingsGeneralSectionFixture,
          revision: "r1",
          config: {
            ...settingsGeneralSectionFixture.config,
            native_apps_enabled: enabled,
            ...times,
          },
        })
      ),
      http.patch("*/api/settings/general", async ({ request }) => {
        const body = (await request.json()) as { config: Record<string, string> };
        write("PATCH", request, body);
        if (refuseSave) return HttpResponse.json({ error: "Not saved" }, { status: 400 });
        const { native_apps_operator_quiet, native_apps_action_timeout } = body.config;
        times = { native_apps_operator_quiet, native_apps_action_timeout };
        return HttpResponse.json({
          ...settingsRestartRequiredMutationFixture,
          lifecycle: "live",
          next_action: "none",
          restart_required: false,
        });
      }),
      http.get("*/api/native-apps/status", () =>
        statusCode === 200
          ? HttpResponse.json({ status })
          : HttpResponse.json({ error: { code: "native_app_not_allowed" } }, { status: statusCode })
      ),
      http.get("*/api/native-apps/grants", async ({ request }) => {
        const rows = grants[new URL(request.url).searchParams.get("profile") ?? ""];
        if (!rows) await delay("infinite");
        return HttpResponse.json({ grants: rows });
      }),
      http.put("*/api/native-apps/grants", async ({ request }) => {
        write("PUT", request, await request.json());
        return HttpResponse.json({});
      }),
      http.delete("*/api/native-apps/grants", ({ request }) => {
        write("DELETE", request);
        return HttpResponse.json({});
      }),
      ...profileHandlers,
      ...workspaceHandlers,
      ...agentHandlers,
    ];
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
    const queryClient = new QueryClient({
      // The status and the grants own their retries, so only the wait between two tries goes away.
      defaultOptions: { queries: { retry: false, retryDelay: 0 }, mutations: { retry: false } },
    });
    const router = createRouter({
      routeTree: createRootRoute({ component: NativeAppsSettings }),
      history: createMemoryHistory({ initialEntries: ["/settings/desktop-apps"] }),
    });
    render(
      <QueryClientProvider client={queryClient}>
        <AgentIdentityProvider>
          <RouterProvider router={router} />
        </AgentIdentityProvider>
      </QueryClientProvider>
    );
  }

  const page = () => screen.findByTestId("settings-page-desktop-apps");
  const block = (agent: string, project: string) =>
    screen.findByRole("region", { name: `${agent} in ${project}` });

  beforeEach(() => {
    enabled = true;
    times = {};
    refuseSave = false;
    status = nativeAppStatusFixture;
    grants = { default: nativeAppGrantFixtures };
    statusCode = 200;
    writes = [];
    openPermission.mockClear();
    resetProfileViews();
    installShell({ platform: "darwin", nativeApps: { openPermission } });
  });

  afterEach(() => {
    installShell(undefined);
    resetProfileViews();
    vi.unstubAllGlobals();
  });

  it("Should be ready while the person uses the computer, and never say that an agent waits", async () => {
    renderPage();
    await page();
    for (const name of ["accessibility", "screen_recording", "input_monitoring"]) {
      expect(screen.getByTestId(`desktop-apps-permission-${name}`)).toHaveTextContent("Allowed");
    }
    expect(screen.getByRole("switch", { name: "Let agents use desktop apps" })).toBeChecked();
    expect(screen.queryByText("Waits for you")).toBeNull();
    expect(screen.queryByRole("note")).toBeNull();
    expect(screen.queryByRole("button", { name: /Open system settings/ })).toBeNull();
  });

  it("Should keep the permissions but lock them while the switch is off", async () => {
    enabled = false;
    status = { enabled: false, platform: "darwin", state: "off" };
    renderPage();
    const numbers = within(await screen.findByTestId("desktop-apps-grant-com.apple.iWork.Numbers"));
    expect(screen.getByRole("switch", { name: "Let agents use desktop apps" })).not.toBeChecked();
    expect(numbers.getByRole("button", { name: "Control" })).toBeDisabled();
    expect(numbers.getByRole("button", { name: "Remove Numbers" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Add an app" })).toBeDisabled();
    expect(screen.queryByTestId("desktop-apps-permission-accessibility")).toBeNull();
    expect(screen.queryByTestId("desktop-apps-quiet")).toBeNull();
  });

  it("Should save each time at once, and show a refusal on the row that the person changed", async () => {
    renderPage();
    const quiet = await screen.findByRole("combobox", { name: "Wait after you use the computer" });
    expect(quiet).toHaveDisplayValue("3 seconds");
    fireEvent.change(quiet, { target: { value: "10" } });
    await waitFor(() => expect(writes).toHaveLength(1));
    await waitFor(() => {
      expect(quiet).toBeEnabled();
      expect(quiet).toHaveDisplayValue("10 seconds");
    });
    expect(writes).toMatchObject([
      {
        method: "PATCH",
        body: {
          expected_revision: "r1",
          config: { native_apps_enabled: true, native_apps_operator_quiet: "10s" },
        },
      },
    ]);

    refuseSave = true;
    const timeout = screen.getByRole("combobox", { name: "Time limit for an action" });
    fireEvent.change(timeout, { target: { value: "60" } });
    expect(
      await within(screen.getByTestId("desktop-apps-timeout")).findByRole("alert")
    ).toHaveTextContent("Not saved");
    expect(timeout).toHaveDisplayValue("30 seconds");
    expect(within(screen.getByTestId("desktop-apps-enabled")).queryByRole("alert")).toBeNull();
  });

  it.each([
    {
      name: "a browser without a system permission",
      shell: undefined,
      change: { state: "permission_missing" },
      text: "The CompozyOS desktop app is required",
    },
    {
      name: "a closed desktop app",
      shell: { nativeApps: { openPermission } },
      change: { state: "desktop_app_required", permissions: [], apps: [] },
      text: "The CompozyOS desktop app is required",
    },
    {
      name: "a desktop app without the permission action",
      shell: { platform: "darwin" },
      change: {},
      text: "Update the CompozyOS desktop app",
    },
    {
      name: "an old desktop app",
      shell: { nativeApps: { openPermission } },
      change: { state: "desktop_app_update_required", permissions: [], apps: [] },
      text: "Update the CompozyOS desktop app",
    },
    {
      name: "a stopped driver",
      shell: { nativeApps: { openPermission } },
      change: { state: "driver_stopped", permissions: [], apps: [] },
      text: "The control of desktop apps stopped",
    },
    {
      name: "Linux without a supported session",
      shell: { nativeApps: { openPermission } },
      change: { platform: "linux", state: "unsupported_platform", permissions: [], apps: [] },
      text: "Agents need a local X11 session with a desktop such as Xfce. Wayland, GNOME, and Cinnamon do not work.",
    },
    {
      name: "a remote session on Windows",
      shell: { nativeApps: { openPermission } },
      change: { platform: "windows", state: "remote_session", permissions: undefined, apps: [] },
      text: "Agents cannot use apps in a remote session",
    },
    {
      name: "a closed desktop app on Windows",
      shell: undefined,
      change: {
        platform: "windows",
        state: "desktop_app_required",
        permissions: undefined,
        apps: [],
      },
      text: "The CompozyOS desktop app is required",
    },
    {
      name: "another system",
      shell: undefined,
      change: { platform: "freebsd", state: "unsupported_platform", permissions: [], apps: [] },
      text: "Agents can use desktop apps only on macOS, Windows (x64) and Linux with X11.",
    },
  ])("Should say what is necessary in $name", async ({ shell, change, text }) => {
    installShell(shell);
    status = { ...nativeAppStatusFixture, ...change };
    renderPage();
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryByTestId("settings-page-desktop-apps-error")).toBeNull();
  });

  it.each(["ready", "operator_active"])(
    "Should not ask for the desktop app in a browser while the daemon reports %s",
    async state => {
      installShell(undefined);
      status = { ...nativeAppStatusFixture, state, active: nativeAppActivityFixture };
      renderPage();
      await block(storyAgentNames.cfo, "launch-hq");
      expect(screen.queryByText("The CompozyOS desktop app is required")).toBeNull();
      expect(screen.queryByRole("note")).toBeNull();
    }
  );

  it.each(["windows", "linux"])(
    "Should be ready on %s without a step for system permissions",
    async platform => {
      installShell({ platform, nativeApps: { openPermission } });
      status = { ...nativeAppStatusFixture, platform, permissions: undefined };
      renderPage();
      await block(storyAgentNames.cfo, "launch-hq");
      expect(screen.getByRole("button", { name: "Add an app" })).toBeEnabled();
      expect(screen.queryByRole("note")).toBeNull();
      expect(screen.queryByTestId(/^desktop-apps-permission-/)).toBeNull();
      expect(screen.queryByRole("button", { name: /Open system settings/ })).toBeNull();
    }
  );

  it("Should read a refusal of the daemon as another computer, not as an error", async () => {
    statusCode = 403;
    renderPage();
    expect(await screen.findByText("The CompozyOS desktop app is required")).toBeInTheDocument();
    expect(screen.queryByTestId("desktop-apps-holder")).toBeNull();
    expect(screen.queryByTestId("desktop-apps-quiet")).toBeNull();
    expect(screen.getByTestId("desktop-apps-refused")).toBeInTheDocument();
  });

  it("Should send only the name of the missing permission to the desktop app", async () => {
    status = {
      ...nativeAppStatusFixture,
      state: "permission_missing",
      permissions: [
        { name: "accessibility", granted: true },
        { name: "screen_recording", granted: false },
        { name: "input_monitoring", granted: true },
      ],
    };
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", { name: "Open system settings for Screen Recording" })
    );
    await waitFor(() => expect(openPermission).toHaveBeenCalledExactlyOnceWith("screen_recording"));
    expect(screen.getByTestId("desktop-apps-permission-screen_recording")).toHaveTextContent(
      "Missing"
    );
  });

  it("Should read Input Monitoring again after the person opens system settings without an active agent", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      status = {
        ...nativeAppStatusFixture,
        state: "permission_missing",
        permissions: [
          { name: "accessibility", granted: true },
          { name: "screen_recording", granted: true },
          { name: "input_monitoring", granted: false },
        ],
      };
      renderPage();
      const button = { name: "Open system settings for Input Monitoring" };
      fireEvent.click(await screen.findByRole("button", button));
      await waitFor(() =>
        expect(openPermission).toHaveBeenCalledExactlyOnceWith("input_monitoring")
      );
      const row = () => screen.getByTestId("desktop-apps-permission-input_monitoring");
      expect(row()).toHaveTextContent("Missing");
      status = nativeAppStatusFixture;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5_000);
      });
      await waitFor(() => expect(row()).toHaveTextContent("Allowed"));
      expect(screen.queryByRole("button", button)).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should show each fixed refusal with its reason and no control", async () => {
    renderPage();
    const refused = within(await screen.findByTestId("desktop-apps-refused"));
    for (const [id, reason] of [
      ["terminal", "It can run any command"],
      ["browser", "Agents have their own browser in CompozyOS"],
      ["password_manager", "It holds your passwords"],
      ["system_settings", "It can change the protection of this computer"],
      ["compozy", "An agent cannot change its own limits"],
    ] as const) {
      expect(refused.getByTestId(`desktop-apps-refused-${id}`)).toHaveTextContent(reason);
    }
    expect(refused.queryAllByRole("button")).toHaveLength(0);
    expect(refused.queryAllByRole("switch")).toHaveLength(0);
  });

  it("Should change one permission of one agent in its own project", async () => {
    renderPage();
    const cfo = within(await block(storyAgentNames.cfo, "launch-hq"));
    await block(storyAgentNames.cto, "User");
    fireEvent.click(
      within(cfo.getByRole("group", { name: "Access to Notes" })).getByRole("button", {
        name: "Control",
      })
    );
    const owner = {
      profile: "default",
      workspace_id: storyWorkspaceIds.hq,
      agent_name: storyAgentNames.cfo,
    };
    await waitFor(() =>
      expect(writes).toEqual([
        { method: "PUT", query: owner, body: { app_id: "com.apple.Notes", access: "control" } },
      ])
    );
    fireEvent.click(cfo.getByRole("button", { name: "Remove Numbers" }));
    await waitFor(() =>
      expect(writes[1]).toEqual({
        method: "DELETE",
        query: { ...owner, app_id: "com.apple.iWork.Numbers" },
      })
    );
  });

  it("Should mark only the app that the agent waits for, and link each stopped session", async () => {
    status = {
      ...nativeAppStatusFixture,
      active: { ...nativeAppActivityFixture, waiting: true },
      stopped: [{ ...stoppedNativeAppRunFixture, session_id: "sess-stopped" }],
    };
    renderPage();
    const cfo = within(await block(storyAgentNames.cfo, "launch-hq"));
    expect(cfo.getByTestId("desktop-apps-grant-com.apple.iWork.Numbers")).toHaveTextContent(
      "Waits for you"
    );
    expect(screen.getAllByText("Waits for you")).toHaveLength(1);
    expect(
      cfo.getByText(`You stopped ${storyAgentNames.cfo}, until your next message`)
    ).toBeInTheDocument();
    expect(
      cfo.getByRole("link", { name: `Open session of ${storyAgentNames.cfo}` })
    ).toHaveAttribute("href", "/session/sess-stopped");
  });

  it("Should hide the rows of the last profile while the next profile loads", async () => {
    renderPage();
    await block(storyAgentNames.cfo, "launch-hq");
    act(() => {
      setProfileView({ kind: "profile", profile: "marketing" });
    });
    expect(await screen.findByTestId("settings-page-desktop-apps-loading")).toBeInTheDocument();
    expect(screen.queryByTestId("desktop-apps-holder")).toBeNull();
  });

  it("Should show a failed read with a retry, and the empty list after it", async () => {
    statusCode = 500;
    grants = { default: [] };
    renderPage();
    const retry = await screen.findByRole("button", { name: "Try again" });
    statusCode = 200;
    fireEvent.click(retry);
    expect(await screen.findByText("No agent can use an app yet")).toBeInTheDocument();
  });
});
