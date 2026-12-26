// Suite: Continue dialog (S4)
// Invariant: the dialog states what travels from the daemon's own preview before anything is
// created, waits for that measurement (a failed or timed-out one offers Try again and lets
// Continue go without it), stops waiting on a submit at its deadline and replays the same key
// on retry, preselects another agent, offers declared routes
// only when the agent has them (route XOR runtime on the wire), and never opens a window for an
// outcome whose child was deleted.
// A remote source uses its own computer and profile, including after a committed refusal.
// Owning layer: SessionContinueDialog with its hooks over MSW. Canonical suite: this file.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse, type HttpHandler } from "msw";
import { use } from "react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import { agentKeys, type AgentPayload } from "@/systems/agent";
import { modelCatalogAllModelsFixture } from "@/systems/model-catalog/mocks/handlers";
import { useSessionWindowDerive } from "@/systems/os/apps/session/use-session-window-derive";
import { OsSessionsDeriveHost } from "@/systems/os/components/os-sessions-derive-host";
import { ProfilePinContext } from "@/systems/profiles/lib/profile-pin-context";
import type {
  RuntimeACPOption,
  RuntimeACPOptionSelection,
  RuntimeModelOption,
  RuntimeProviderOption,
  RuntimeSelectorValue,
} from "@/systems/runtime";
import { workspaceDetailFixture } from "@/systems/workspace/mocks";
import { createMswFetch } from "@/test/msw-fetch";

import type { ContinueSessionRequest } from "../../adapters/session-derive-api";
import { SessionDeriveContext } from "../../contexts/session-derive-context-value";
import { sessionScopedDetailOptions } from "../../lib/query-options";
import { sessionDeriveTimedOut } from "../../hooks/use-session-derive";
import {
  resolveSessionContinueRuntime,
  SESSION_CONTINUE_DEFAULT_ROUTE,
} from "../../lib/session-continue-runtime";
import {
  continuedSessionFixture,
  deriveAgentsFixture,
  derivePreviewFixture,
  deriveResultFixture,
  deriveRoutedAgentsFixture,
  deriveSourceSessionFixture,
  deriveTruncatedPreviewFixture,
} from "../../mocks/derive-fixtures";
import {
  sessionDeriveHandlers,
  type SessionDeriveHandlerOptions,
} from "../../mocks/derive-handlers";
import type { SessionPayload } from "../../types";
import { SessionContinueDialog } from "../session-continue-dialog";
import { SessionDeriveHost } from "../session-derive-host";

const agents = vi.hoisted(() => ({ data: [] as AgentPayload[] }));
const deadlines = vi.hoisted(() => ({ submit: 60_000 }));
vi.mock("../../lib/session-derive-deadline", async importOriginal => ({
  ...(await importOriginal<object>()),
  get SESSION_DERIVE_SUBMIT_TIMEOUT_MS() {
    return deadlines.submit;
  },
}));
const runtimeCatalog = vi.hoisted(() => ({
  providers: [] as RuntimeProviderOption[],
  models: [] as RuntimeModelOption[],
}));

const jumpToSession = vi.hoisted(() => vi.fn());
vi.mock("@/systems/os/hooks/use-attention-jump", () => ({
  useAttentionJump: () => jumpToSession,
}));

vi.mock("../../hooks/use-session-continue-runtime-options", async importOriginal => {
  const actual =
    await importOriginal<typeof import("../../hooks/use-session-continue-runtime-options")>();
  return {
    useSessionContinueRuntimeOptions: (
      ...[workspace, enabled, scope]: Parameters<typeof actual.useSessionContinueRuntimeOptions>
    ) => {
      const inspectCatalog = scope.computerId === "cmp_remote" || workspace === "";
      const live = actual.useSessionContinueRuntimeOptions(
        workspace,
        enabled && inspectCatalog,
        scope
      );
      return inspectCatalog
        ? live
        : {
            providers: runtimeCatalog.providers,
            models: runtimeCatalog.models,
            loading: false,
            refreshing: false,
            refresh: () => undefined,
            catalogError: null,
          };
    },
  };
});

const source = { ...deriveSourceSessionFixture, supports_source_replacement: true };
const workspaceId = source.workspace_id ?? "";
const localProfile = "local-profile";
const remoteWorkspaceWithoutProviders = http.get(
  `*/c/cmp_remote/api/workspaces/${workspaceId}`,
  () => HttpResponse.json({ ...workspaceDetailFixture, providers: [] })
);
let handlers: HttpHandler[] = [];

interface RenderDialogOptions extends SessionDeriveHandlerOptions {
  session?: SessionPayload;
  extraHandlers?: HttpHandler[];
  host?: "window" | "list";
}

function RequestContinue({ session }: { session: SessionPayload }) {
  const request = use(SessionDeriveContext);
  return (
    <button type="button" onClick={() => request?.(session)}>
      Open Continue
    </button>
  );
}

function TestSessionWindowDerive({
  session,
  openInThisWindow,
}: {
  session: SessionPayload;
  openInThisWindow: (child: SessionPayload) => void;
}) {
  const { deriveHost, openInNewWindow } = useSessionWindowDerive({ session, workspaceId });
  return (
    <SessionDeriveHost
      host={deriveHost}
      openInNewWindow={openInNewWindow}
      openInThisWindow={openInThisWindow}
    >
      <RequestContinue session={session} />
    </SessionDeriveHost>
  );
}

function renderDialog({
  session = source,
  extraHandlers = [],
  host,
  ...options
}: RenderDialogOptions = {}) {
  handlers = [
    ...extraHandlers,
    ...sessionDeriveHandlers({ ...options, computerId: session.computerId }),
  ];
  const openInNewWindow = vi.fn<(child: SessionPayload) => void>();
  const openInThisWindow = vi.fn<(child: SessionPayload) => void>();
  const onOpenChange = vi.fn();
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  queryClient.setQueryData(agentKeys.list(workspaceId, localProfile), agents.data);
  const view =
    host === "window" ? (
      <TestSessionWindowDerive session={session} openInThisWindow={openInThisWindow} />
    ) : host === "list" ? (
      <OsSessionsDeriveHost workspaceId={workspaceId}>
        {() => <RequestContinue session={session} />}
      </OsSessionsDeriveHost>
    ) : (
      <SessionContinueDialog
        onOpenChange={onOpenChange}
        open
        placement={{ openInNewWindow, openInThisWindow }}
        source={session}
        workspaceId={session.workspace_id ?? ""}
      />
    );
  render(
    <QueryClientProvider client={queryClient}>
      <UIProvider reducedMotion="never" skipAnimations>
        <ProfilePinContext value={localProfile}>{view}</ProfilePinContext>
      </UIProvider>
    </QueryClientProvider>
  );
  return { openInNewWindow, openInThisWindow, onOpenChange, queryClient };
}

describe("SessionContinueDialog", () => {
  beforeEach(() => {
    agents.data = deriveAgentsFixture;
    jumpToSession.mockClear();
    runtimeCatalog.providers = [];
    runtimeCatalog.models = [];
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    deadlines.submit = 60_000;
  });

  it("Should preselect another agent and enable Continue once the preview is measured", async () => {
    renderDialog();

    expect(screen.getByTestId("session-derive-preview")).toHaveTextContent("Measuring…");
    expect(screen.getByTestId("session-continue-submit")).toBeDisabled();

    await waitFor(() =>
      expect(screen.getByTestId("session-derive-preview")).toHaveTextContent(
        "Carries over 42 messages · 61.3 KiB"
      )
    );
    expect(screen.getByTestId("session-continue-agent-select")).toHaveTextContent("codex");
    expect(screen.getByTestId("session-continue-runtime-select")).toBeInTheDocument();
    expect(screen.queryByTestId("session-continue-route-select")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-continue-submit")).toBeEnabled();
    expect(screen.getByTestId("session-continue-source-note")).toHaveTextContent(
      "From Refactor flaky manager tests · Claude"
    );
  });

  it.each(["window", "list"] as const)(
    "Should land a remote User replacement from the %s host after refusal",
    async host => {
      const user = userEvent.setup();
      const computerId = "cmp_remote";
      const profile = "remote-work";
      const session = { ...source, scope: "user", workspace_id: undefined, profile_name: profile };
      const remoteAgent = {
        ...deriveAgentsFixture[1]!,
        name: "remote-coder",
        label: "Remote coder",
        kind: "on_demand",
      };
      const alwaysOn = {
        ...remoteAgent,
        name: "remote-lead",
        label: "Remote lead",
        kind: "always_on",
      };
      const child = continuedSessionFixture(session, remoteAgent.name);
      const remoteSourcePath = `/c/${computerId}/api/workspaces/%40user/sessions/${session.id}`;
      const onContinue = vi.fn<(request: ContinueSessionRequest, url: URL) => void>();
      const readCatalog = vi.fn<(profile: string | null) => void>();
      const measure = vi.fn<(profile: string | null) => void>();
      const { openInThisWindow } = renderDialog({
        session: { ...session, computerId },
        host,
        extraHandlers: [
          http.get("*/c/cmp_remote/api/agents", ({ request }) => {
            readCatalog(new URL(request.url).searchParams.get("profile"));
            return HttpResponse.json({ agents: [deriveAgentsFixture[0], alwaysOn, remoteAgent] });
          }),
          http.get("*/c/cmp_remote/api/providers", () => HttpResponse.json({ providers: [] })),
          http.get(
            "*/c/cmp_remote/api/workspaces/:workspaceId/sessions/:sessionId/derive/preview",
            ({ params, request }) => {
              expect(params.workspaceId).toBe("@user");
              expect(params.sessionId).toBe(session.id);
              measure(new URL(request.url).searchParams.get("profile"));
              return HttpResponse.json(derivePreviewFixture);
            }
          ),
        ],
        onContinue,
        result: { status: 422, error: "Prompt refused", child_session_id: child.id },
        committedChild: child,
      });

      await user.click(screen.getByRole("button", { name: "Open Continue" }));
      await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
      expect(readCatalog).toHaveBeenCalledExactlyOnceWith(profile);
      expect(measure).toHaveBeenCalledExactlyOnceWith(profile);
      const picker = screen.getByTestId("session-continue-agent-select");
      expect(picker).toHaveTextContent("Remote coder");
      await user.click(picker);
      expect(await screen.findByRole("option", { name: /Remote coder/ })).toBeInTheDocument();
      expect(screen.queryByRole("option", { name: /Remote lead/ })).not.toBeInTheDocument();
      await user.keyboard("{Escape}");
      await user.click(screen.getByTestId("session-continue-submit"));

      const openChild = await screen.findByTestId("session-continue-open-committed-child");
      expect(onContinue).toHaveBeenCalledOnce();
      const [body, url] = onContinue.mock.calls[0]!;
      expect(decodeURIComponent(url.pathname)).toBe(
        `${decodeURIComponent(remoteSourcePath)}/continue`
      );
      expect(url.searchParams.get("profile")).toBe(profile);
      expect(body).toMatchObject({ agent_name: remoteAgent.name, replace_source: true });
      await user.click(openChild);

      if (host === "window") {
        await waitFor(() =>
          expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith({ ...child, computerId })
        );
        expect(jumpToSession).not.toHaveBeenCalled();
      } else {
        await waitFor(() =>
          expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
            sessionId: child.id,
            agentName: child.agent_name,
            computerId,
            workspaceId: "",
            replaceSessionId: session.id,
          })
        );
        expect(openInThisWindow).not.toHaveBeenCalled();
      }
    }
  );

  // Invariant: an older remote requests plain Continue and uses the source window.
  // Owner: Continue dialog capability gate. Suite: SessionContinueDialog.
  it("Should omit replacement and keep the source window on an older remote daemon", async () => {
    const user = userEvent.setup();
    const computerId = "cmp_remote";
    const child = continuedSessionFixture(source);
    const onContinue = vi.fn<(request: ContinueSessionRequest, url: URL) => void>();
    const { openInThisWindow, openInNewWindow } = renderDialog({
      session: { ...source, computerId, supports_source_replacement: undefined },
      extraHandlers: [
        remoteWorkspaceWithoutProviders,
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json({ agents: deriveAgentsFixture })
        ),
      ],
      result: deriveResultFixture(child),
      onContinue,
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));

    await waitFor(() =>
      expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith({ ...child, computerId })
    );
    expect(openInNewWindow).not.toHaveBeenCalled();
    expect(onContinue.mock.calls[0]?.[0]).not.toHaveProperty("replace_source");
  });

  it("Should explain a refused remote agent catalog", async () => {
    renderDialog({
      session: { ...source, computerId: "cmp_remote" },
      extraHandlers: [
        remoteWorkspaceWithoutProviders,
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json({ error: "This device needs settings access." }, { status: 403 })
        ),
      ],
    });

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "This device needs settings access."
    );
    expect(screen.getByTestId("session-continue-submit")).toBeDisabled();
  });

  // Invariant: the sessions permission alone gives the agents and routes that Continue offers.
  // Owner and canonical suite: this Continue dialog.
  it("Should offer agents and routes with only the sessions permission", async () => {
    const user = userEvent.setup();
    const sent: ContinueSessionRequest[] = [];
    renderDialog({
      session: { ...source, computerId: "cmp_remote" },
      onContinue: request => sent.push(request),
      extraHandlers: [
        remoteWorkspaceWithoutProviders,
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json(
            { error: "This device needs settings access.", code: "remote_scope_denied" },
            { status: 403 }
          )
        ),
        http.get("*/c/cmp_remote/api/sessions/agent-choices", () =>
          HttpResponse.json({
            agents: [
              { name: "claude", label: "claude", appearance: {}, provider: "claude" },
              {
                name: "codex",
                label: "codex",
                appearance: {},
                provider: "codex",
                fallback_chain: [{ provider: "claude", model: "opus" }],
              },
            ],
            instances: [],
          })
        ),
      ],
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    expect(screen.queryByText("This device needs settings access.")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("session-continue-route-select"));
    await user.click(await screen.findByRole("option", { name: /Route 1/ }));
    await user.click(screen.getByTestId("session-continue-submit"));

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ agent_name: "codex", route: 1 });
  });

  it.each([
    { scope: "user", computerId: undefined },
    { scope: "user", computerId: "cmp_remote" },
    { scope: "workspace", computerId: "cmp_remote" },
  ] as const)(
    "Should resolve the $scope runtime from the source profile on $computerId",
    async ({ scope, computerId }) => {
      const profile = "source-profile";
      const prefix = computerId ? "*/c/cmp_remote" : "*";
      const workspace = scope === "user" ? undefined : workspaceId;
      const providerPath = scope === "user" ? "/api/providers" : `/api/workspaces/${workspace}`;
      const readProviders = vi.fn<(url: URL) => void>();
      const readModels = vi.fn<(url: URL) => void>();
      renderDialog({
        session: { ...source, computerId, profile_name: profile, workspace_id: workspace, scope },
        extraHandlers: [
          http.get(`${prefix}/api/agents`, () =>
            HttpResponse.json({ agents: deriveAgentsFixture })
          ),
          http.get(`${prefix}${providerPath}`, ({ request }) => {
            readProviders(new URL(request.url));
            const providers = [{ name: "codex", enabled: true, display_name: "Remote Codex" }];
            return HttpResponse.json(
              scope === "user" ? { providers } : { providers: [], profile_providers: providers }
            );
          }),
          http.get(`${prefix}/api/model-catalog/models`, ({ request }) => {
            readModels(new URL(request.url));
            return HttpResponse.json({ models: modelCatalogAllModelsFixture });
          }),
          http.get(`${prefix}/api/model-catalog/sources/status`, () =>
            HttpResponse.json({ sources: [] })
          ),
        ],
      });

      await waitFor(() =>
        expect(screen.getByTestId("session-continue-runtime-select")).toBeEnabled()
      );
      await waitFor(() => expect(readModels).toHaveBeenCalledOnce());
      expect(readProviders.mock.calls[0]?.[0].searchParams.get("profile")).toBe(profile);
      expect(readProviders.mock.calls[0]?.[0].searchParams.get("include_profile_providers")).toBe(
        scope === "user" ? null : "true"
      );
      expect(readModels.mock.calls[0]?.[0].searchParams.get("profile")).toBe(profile);
      expect(readModels.mock.calls[0]?.[0].searchParams.get("workspace_id")).toBe(
        workspace ?? null
      );
    }
  );

  it("Should show a failed remote provider overlay and leave runtime selection unavailable", async () => {
    renderDialog({
      session: { ...source, computerId: "cmp_remote", profile_name: "source-profile" },
      extraHandlers: [
        http.get("*/c/cmp_remote/api/agents", () =>
          HttpResponse.json({ agents: deriveAgentsFixture })
        ),
        http.get(`*/c/cmp_remote/api/workspaces/${workspaceId}`, () =>
          HttpResponse.json({
            providers: [{ name: "codex", enabled: true }],
            profile_providers_unavailable: true,
          })
        ),
      ],
    });

    expect(
      await screen.findByText("Couldn't load providers for this profile.")
    ).toBeInTheDocument();
    expect(screen.getByTestId("session-continue-runtime-select")).toBeDisabled();
  });

  // Invariant: Continue tells the operator who needs to answer before a switch.
  it.each([
    [
      "replies",
      "This session is waiting for a reply from another session. Try again when it arrives.",
    ],
    [
      "reply_owed",
      "Another session is waiting for a reply from this session. Try again after this session answers.",
    ],
  ])("Should explain a blocked switch from the %s work kind", async (work, message) => {
    const user = userEvent.setup();
    renderDialog({
      result: {
        status: 409,
        code: "derive_source_busy",
        error: "This session still has pending work.",
        details: { work },
      },
    });
    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(message);
  });

  it("Should keep Continue available with Try again when the preview cannot be measured", async () => {
    const user = userEvent.setup();
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ preview: "error", onContinue: request => sent.push(request) });

    expect(screen.getByTestId("session-continue-submit")).toBeDisabled();
    await waitFor(() =>
      expect(screen.getByTestId("session-derive-preview")).toHaveTextContent(
        "Couldn't measure this session's context.The conversation still carries over."
      )
    );
    expect(screen.getByTestId("session-derive-preview-retry")).toBeEnabled();
    await user.click(screen.getByTestId("session-continue-submit"));

    await waitFor(() => expect(sent).toHaveLength(1));
  });

  it("Should stop waiting at the deadline and replay the same key on retry", async () => {
    deadlines.submit = 50;
    const user = userEvent.setup();
    const sent: ContinueSessionRequest[] = [];
    const child = continuedSessionFixture();
    const { openInThisWindow } = renderDialog({
      onContinue: request => sent.push(request),
      result: ["pending", deriveResultFixture(child, { replayed: true })],
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      sessionDeriveTimedOut()
    );
    await user.click(screen.getByTestId("session-continue-submit"));

    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledExactlyOnceWith(child));
    expect(sent[1]?.idempotency_key).toBe(sent[0]?.idempotency_key);
  });

  it("Should allow Continue when the busy preview cannot refresh the source", async () => {
    const user = userEvent.setup();
    const session: SessionPayload = { ...source, state: "active", badge: "running" };
    const onContinue = vi.fn();
    const { queryClient } = renderDialog({
      session,
      onContinue,
      preview: { ...derivePreviewFixture, source_turn_in_progress: true },
      extraHandlers: [
        http.get("*/api/sessions/:id", () =>
          HttpResponse.json({ error: "The computer is offline." }, { status: 503 })
        ),
      ],
    });
    const key = sessionScopedDetailOptions(session.id, { profile: session.profile_name }).queryKey;
    await waitFor(() => expect(queryClient.getQueryState(key)?.status).toBe("error"));
    const submit = screen.getByTestId("session-continue-submit");
    await waitFor(() => expect(submit).toBeEnabled());
    expect(screen.queryByTestId("session-derive-preview-turn")).not.toBeInTheDocument();
    await user.click(submit);
    await waitFor(() => expect(onContinue).toHaveBeenCalledTimes(1));
  });

  it("Should block source replacement until the active turn ends", async () => {
    const session: SessionPayload = { ...source, state: "active", badge: "running" };
    const onContinue = vi.fn();
    const { queryClient } = renderDialog({
      session,
      onContinue,
      preview: { ...derivePreviewFixture, source_turn_in_progress: true },
      extraHandlers: [http.get("*/api/sessions/:id", () => HttpResponse.json({ session }))],
    });
    const key = sessionScopedDetailOptions(session.id, { profile: session.profile_name }).queryKey;
    await waitFor(() => expect(queryClient.getQueryData(key)).toMatchObject({ badge: "running" }));
    expect(screen.getByTestId("session-derive-preview-turn")).toHaveTextContent(
      /Wait for the current turn/
    );
    const submit = screen.getByTestId("session-continue-submit");
    expect(submit).toBeDisabled();
    fireEvent.submit(submit.closest("form")!);
    expect(onContinue).not.toHaveBeenCalled();
    queryClient.setQueryData(key, {
      ...session,
      badge: "idle",
      activity: undefined,
      health: undefined,
    });
    await waitFor(() => expect(submit).toBeEnabled());
    expect(screen.queryByTestId("session-derive-preview-turn")).not.toBeInTheDocument();
  });

  it("Should state the omitted count and keep Continue enabled for a truncated preview", async () => {
    renderDialog({ preview: deriveTruncatedPreviewFixture });

    await waitFor(() =>
      expect(screen.getByTestId("session-derive-preview")).toHaveTextContent(
        "Carries over 30 of 42 messages · 128 KiB"
      )
    );
    expect(screen.getByTestId("session-derive-preview-omitted")).toHaveTextContent(
      "12 earlier messages omitted to fit the context budget."
    );
    expect(screen.getByTestId("session-continue-submit")).toBeEnabled();
  });

  it("Should label colliding routes by account and send the route without a runtime", async () => {
    const user = userEvent.setup();
    agents.data = [...deriveRoutedAgentsFixture].reverse();
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ onContinue: request => sent.push(request) });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    // codex is first now; claude is the source's own agent, so pick it explicitly.
    await user.click(screen.getByTestId("session-continue-agent-select"));
    await user.click(await screen.findByRole("option", { name: /claude/ }));

    await user.click(screen.getByTestId("session-continue-route-select"));
    const options = await screen.findAllByRole("option");
    expect(options.map(option => option.textContent)).toEqual([
      "Default",
      "Route 1 · claude · opus",
      "Route 2 · claude · opus · 3f9a…",
    ]);
    await user.click(options[2]!);
    expect(screen.queryByTestId("session-continue-runtime-select")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("session-continue-submit"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ agent_name: "claude", route: 2 });
    expect(sent[0]).not.toHaveProperty("runtime");
  });

  // Invariant: an explicit speed choice travels as-is. Omitting `normal` would let the
  // daemon restore a fast-default agent's speed, so the child would run fast anyway.
  it("Should send normal speed when a fast-default agent is switched to normal", async () => {
    const user = userEvent.setup();
    agents.data = deriveAgentsFixture.map(agent =>
      agent.name === "codex"
        ? {
            ...agent,
            model: "gpt-5.4",
            speed: "fast",
            effective_runtime: {
              provider: "codex",
              model: "gpt-5.4",
              speed: "fast",
              sources: { provider: "agent", model: "agent", speed: "agent" },
            },
          }
        : agent
    );
    runtimeCatalog.providers = [{ id: "codex", name: "Codex", runtime_provider: "codex" }];
    runtimeCatalog.models = [
      {
        id: "gpt-5.4",
        provider: "codex",
        name: "gpt-5.4",
        efforts: [],
        availability: "live",
        curated: true,
        configurations: [{ reasoning_effort: "", fast: true }],
      },
    ];
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ onContinue: request => sent.push(request) });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-runtime-select"));
    const speedSwitch = await screen.findByTestId("runtime-selector-speed");
    expect(speedSwitch).toHaveAttribute("aria-checked", "true");
    await user.click(speedSwitch);
    await user.keyboard("{Escape}");

    await user.click(screen.getByTestId("session-continue-submit"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.runtime).toMatchObject({ provider: "codex", speed: "normal" });
  });

  it.each([
    { edit: "none", effort: "high", speed: "normal" },
    { edit: "speed", effort: "high", speed: "fast" },
    { edit: "reasoning", effort: "medium", speed: "normal" },
    { edit: "unsupported reasoning", effort: "high", speed: "normal" },
    { edit: "advanced option", effort: "high", speed: "normal" },
    { edit: "provider", effort: "high", speed: "normal" },
    { edit: "none-only model", effort: "high", speed: "normal" },
  ] as const)(
    // Invariant: inherited ACP values remain visible; only explicit differences are submitted.
    // Owning layer and canonical suite: this Continue dialog request boundary.
    "Should preserve inherited ACP values after a $edit edit",
    async ({ edit, effort, speed }) => {
      const user = userEvent.setup();
      agents.data = deriveAgentsFixture.map(agent =>
        agent.name === "codex"
          ? {
              ...agent,
              effective_runtime: {
                provider: "codex",
                model: "gpt-6-astra",
                reasoning_effort: edit === "unsupported reasoning" ? "max" : "high",
                speed: "normal",
                acp_options: [
                  { id: "mode", value_id: "bypassPermissions" },
                  { id: "thinking", bool_value: true },
                ],
                sources: {
                  provider: "agent",
                  model: "agent",
                  reasoning_effort: "agent",
                  speed: "agent",
                },
              },
            }
          : agent
      );
      runtimeCatalog.providers = [
        { id: "codex", name: "Codex", runtime_provider: "codex" },
        { id: "claude", name: "Claude", runtime_provider: "claude" },
      ];
      runtimeCatalog.models = [
        {
          id: "gpt-6-astra",
          provider: "codex",
          name: "GPT-6-Astra",
          efforts: edit === "none-only model" ? ["none"] : ["medium", "high"],
          availability: "live",
          curated: true,
          configurations:
            edit === "none-only model"
              ? [{ reasoning_effort: "none" }]
              : [
                  { reasoning_effort: "medium", fast: true },
                  { reasoning_effort: "high", fast: true },
                ],
          acp_options: [
            { id: "thinking", label: "Thinking", kind: "boolean", current_bool: false },
            {
              id: "mode",
              kind: "select",
              values: [{ value: "bypassPermissions" }],
            },
          ],
        },
      ];
      if (edit === "provider") {
        runtimeCatalog.models.push({
          id: "opus-target",
          provider: "claude",
          name: "Opus target",
          efforts: ["high"],
          availability: "live",
          curated: true,
          acp_options: [
            { id: "thinking", label: "Thinking", kind: "boolean", current_bool: false },
          ],
        });
      }
      if (edit === "none-only model") {
        runtimeCatalog.models.push({
          ...runtimeCatalog.models[0]!,
          id: "reasoning-target",
          name: "Reasoning target",
          efforts: ["high"],
          configurations: [{ reasoning_effort: "high" }],
        });
      }
      const sent: ContinueSessionRequest[] = [];
      renderDialog({ onContinue: request => sent.push(request) });

      await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
      if (edit === "unsupported reasoning") {
        // An omitted effort would restore the unsupported agent default at launch.
        // Refuse visibly until the user confirms an advertised effort.
        await user.click(screen.getByTestId("session-continue-submit"));
        expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
          "Choose a reasoning effort supported by this model before continuing."
        );
        expect(sent).toHaveLength(0);
      }
      if (edit === "none-only model") {
        await user.click(screen.getByTestId("session-continue-submit"));
        expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
          "This model does not support the configured reasoning effort. Choose another model or agent."
        );
        expect(sent).toHaveLength(0);
      }
      await user.click(screen.getByTestId("session-continue-runtime-select"));
      await user.click(await screen.findByTestId("runtime-selector-advanced-toggle"));
      const thinking = await screen.findByTestId("runtime-selector-option-thinking");
      expect(thinking).toHaveAttribute("aria-checked", "true");
      if (edit !== "none") {
        if (edit === "speed") await user.click(await screen.findByTestId("runtime-selector-speed"));
        else if (edit === "advanced option") await user.click(thinking);
        else if (edit === "provider") {
          await user.click(screen.getByRole("option", { name: /Opus target/ }));
        } else if (edit === "none-only model") {
          await user.click(screen.getByRole("option", { name: /Reasoning target/ }));
          fireEvent.keyDown(await screen.findByTestId("runtime-selector-reasoning-track"), {
            key: "End",
          });
        } else {
          fireEvent.keyDown(await screen.findByTestId("runtime-selector-reasoning-track"), {
            key: edit === "reasoning" ? "Home" : "End",
          });
        }
      }
      await user.keyboard("{Escape}");
      expect(screen.queryByTestId("session-continue-submit-error")).not.toBeInTheDocument();
      await user.click(screen.getByTestId("session-continue-submit"));
      await waitFor(() => expect(sent).toHaveLength(1));
      expect(sent[0]?.runtime).toEqual({
        provider: edit === "provider" ? "claude" : "codex",
        model:
          edit === "provider"
            ? "opus-target"
            : edit === "none-only model"
              ? "reasoning-target"
              : "gpt-6-astra",
        reasoning_effort: effort,
        speed,
        ...(edit === "advanced option"
          ? { acp_options: [{ id: "thinking", bool_value: false }] }
          : edit === "provider"
            ? { acp_options: [{ id: "thinking", bool_value: true }] }
            : {}),
      });
    }
  );

  // Invariant: losing catalog capability data cannot erase a confirmed reasoning effort.
  // Owning layer and canonical suite: the Continue dialog's submission boundary.
  it.each(["unobserved", "missing"] as const)(
    "Should preserve chosen effort when model capabilities become $0",
    async catalogState => {
      const user = userEvent.setup();
      agents.data = deriveAgentsFixture.map(agent =>
        agent.name === "codex"
          ? {
              ...agent,
              effective_runtime: {
                provider: "codex",
                model: "gpt-6-astra",
                reasoning_effort: "medium",
                sources: { provider: "agent", model: "agent", reasoning_effort: "agent" },
              },
            }
          : agent
      );
      runtimeCatalog.providers = [{ id: "codex", name: "Codex", runtime_provider: "codex" }];
      runtimeCatalog.models = [
        {
          id: "gpt-6-astra",
          provider: "codex",
          name: "GPT-6-Astra",
          efforts: ["medium", "high"],
          availability: "live",
          curated: true,
        },
      ];
      const sent: ContinueSessionRequest[] = [];
      renderDialog({ onContinue: request => sent.push(request) });
      await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
      await user.click(screen.getByTestId("session-continue-runtime-select"));
      fireEvent.keyDown(await screen.findByTestId("runtime-selector-reasoning-track"), {
        key: "End",
      });
      await user.keyboard("{Escape}");
      runtimeCatalog.models =
        catalogState === "missing"
          ? []
          : runtimeCatalog.models.map(model => ({ ...model, efforts: [] }));
      await user.type(screen.getByTestId("session-continue-message"), "continue");
      await user.click(screen.getByTestId("session-continue-submit"));
      await waitFor(() => expect(sent).toHaveLength(1));
      expect(sent[0]?.runtime).toEqual({
        provider: "codex",
        model: "gpt-6-astra",
        reasoning_effort: "high",
        speed: "normal",
      });
    }
  );

  // Invariant: Cursor's observed effort/speed combinations gate creation, while unknown
  // combinations remain daemon-validated; correcting a local error preserves API errors.
  // Owning layer and canonical suite: this Continue dialog request boundary.
  it.each([true, false])("Should validate Cursor combinations when observed=%s", async observed => {
    const user = userEvent.setup();
    agents.data = deriveAgentsFixture.map(agent =>
      agent.name === "codex"
        ? {
            ...agent,
            effective_runtime: {
              provider: "cursor-alias",
              model: "composer",
              reasoning_effort: "high",
              speed: "normal",
              sources: {
                provider: "agent",
                model: "agent",
                reasoning_effort: "agent",
                speed: "agent",
              },
            },
          }
        : agent
    );
    runtimeCatalog.providers = [{ id: "cursor-alias", name: "Cursor", runtime_provider: "cursor" }];
    runtimeCatalog.models = [
      {
        id: "composer",
        provider: "cursor-alias",
        name: "Composer",
        efforts: ["low", "high"],
        availability: "live",
        curated: true,
        configurations: observed
          ? [
              { reasoning_effort: "high", fast: true },
              { reasoning_effort: "low", fast: false },
            ]
          : [
              { reasoning_effort: "high", fast: null },
              { reasoning_effort: "low", fast: null },
            ],
      },
    ];
    const sent: ContinueSessionRequest[] = [];
    renderDialog({
      onContinue: request => sent.push(request),
      result: {
        status: 422,
        error: "provider unavailable",
        code: "model_unavailable",
      },
    });
    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    if (observed) {
      expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
        "Choose a supported reasoning effort and speed combination before continuing."
      );
      expect(sent).toHaveLength(0);
      await user.type(screen.getByTestId("session-continue-message"), "continue");
      expect(screen.getByTestId("session-continue-submit-error")).toHaveTextContent(
        "Choose a supported reasoning effort and speed combination before continuing."
      );
      await user.click(screen.getByTestId("session-continue-runtime-select"));
      await user.click(await screen.findByTestId("runtime-selector-speed"));
      await user.keyboard("{Escape}");
      expect(screen.queryByTestId("session-continue-submit-error")).not.toBeInTheDocument();
      await user.click(screen.getByTestId("session-continue-submit"));
    }
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.runtime).toMatchObject({
      reasoning_effort: "high",
      speed: observed ? "fast" : "normal",
    });
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "provider unavailable"
    );
    await user.click(screen.getByTestId("session-continue-runtime-select"));
    fireEvent.keyDown(await screen.findByTestId("runtime-selector-reasoning-track"), {
      key: "Home",
    });
    if (observed) await user.click(await screen.findByTestId("runtime-selector-speed"));
    await user.keyboard("{Escape}");
    expect(screen.getByTestId("session-continue-submit-error")).toHaveTextContent(
      "provider unavailable"
    );
  });

  function seedCursorCatalog(
    effectiveRuntime: Partial<NonNullable<AgentPayload["effective_runtime"]>>,
    model: Partial<RuntimeModelOption>
  ) {
    agents.data = deriveAgentsFixture.map(agent =>
      agent.name === "codex"
        ? {
            ...agent,
            effective_runtime: {
              provider: "cursor-alias",
              model: "composer",
              speed: "normal",
              sources: { provider: "agent", model: "agent", speed: "agent" },
              ...effectiveRuntime,
            },
          }
        : agent
    );
    runtimeCatalog.providers = [{ id: "cursor-alias", name: "Cursor", runtime_provider: "cursor" }];
    runtimeCatalog.models = [
      {
        id: "composer",
        provider: "cursor-alias",
        name: "Composer",
        efforts: ["low", "high"],
        availability: "live",
        curated: true,
        ...model,
      },
    ];
  }

  async function openAdvancedRuntime(user: ReturnType<typeof userEvent.setup>) {
    await user.click(screen.getByTestId("session-continue-runtime-select"));
    await user.click(await screen.findByTestId("runtime-selector-advanced-toggle"));
  }

  const contextWindowOption: RuntimeACPOption = {
    id: "context_window",
    label: "Context window",
    kind: "select",
    values: [{ value: "200k" }, { value: "1m" }],
  };

  // Invariant: Cursor preflight resolves an omitted effort as the daemon does, without
  // putting the resolved default on the wire. Canonical suite: this request boundary.
  it("Should validate an omitted effort against the advertised default and keep it omitted", async () => {
    const user = userEvent.setup();
    seedCursorCatalog(
      {},
      {
        default_effort: "high",
        configurations: [
          { reasoning_effort: "high", fast: true },
          { reasoning_effort: "low", fast: false },
        ],
      }
    );
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ onContinue: request => sent.push(request) });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "Choose a supported reasoning effort and speed combination before continuing."
    );
    expect(sent).toHaveLength(0);

    await user.click(screen.getByTestId("session-continue-runtime-select"));
    await user.click(await screen.findByTestId("runtime-selector-speed"));
    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-continue-submit"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.runtime).toEqual({
      provider: "cursor-alias",
      model: "composer",
      speed: "fast",
    });
  });

  // Invariant: a known thinking requirement is refused before creation and satisfied
  // through the existing advanced control. Canonical suite: this request boundary.
  it("Should require the thinking setting an observed Cursor configuration needs", async () => {
    const user = userEvent.setup();
    seedCursorCatalog(
      { reasoning_effort: "high" },
      {
        configurations: [{ reasoning_effort: "high", fast: false, thinking: true }],
        acp_options: [{ id: "thinking", label: "Thinking", kind: "boolean", current_bool: false }],
      }
    );
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ onContinue: request => sent.push(request) });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "Choose a thinking setting supported by this reasoning effort and speed before continuing."
    );
    expect(sent).toHaveLength(0);

    await openAdvancedRuntime(user);
    await user.click(await screen.findByTestId("runtime-selector-option-thinking"));
    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-continue-submit"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.runtime).toEqual({
      provider: "cursor-alias",
      model: "composer",
      reasoning_effort: "high",
      speed: "normal",
      acp_options: [{ id: "thinking", bool_value: true }],
    });
  });

  // Invariant: an omitted option keeps inheriting, so Provider default launches the value the
  // control displays or refuses when no default is known. Canonical suite: this request boundary.
  it.each([
    { advertised: "200k", display: "200k" },
    { advertised: undefined, display: "" },
  ])(
    "Should launch what Provider default displays when the default is $advertised",
    async ({ advertised, display }) => {
      const user = userEvent.setup();
      seedCursorCatalog(
        { acp_options: [{ id: "context_window", value_id: "1m" }] },
        { acp_options: [{ ...contextWindowOption, current_value_id: advertised }] }
      );
      const sent: ContinueSessionRequest[] = [];
      renderDialog({ onContinue: request => sent.push(request) });

      await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
      await openAdvancedRuntime(user);
      const control = await screen.findByTestId("runtime-selector-option-context_window");
      expect(control).toHaveValue("1m");
      await user.selectOptions(control, "");
      expect(screen.getByTestId("runtime-selector-option-context_window")).toHaveValue(display);
      await user.keyboard("{Escape}");
      await user.click(screen.getByTestId("session-continue-submit"));

      if (advertised) {
        await waitFor(() => expect(sent).toHaveLength(1));
        expect(sent[0]?.runtime?.acp_options).toEqual([
          { id: "context_window", value_id: advertised },
        ]);
        return;
      }
      expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
        'This provider doesn\'t advertise a default for "Context window". Choose a value before continuing.'
      );
      expect(sent).toHaveLength(0);
    }
  );

  // Invariant: the daemon's permission restriction decides what is shown as inherited, and an
  // excluded unrestricted option never becomes a session override. Canonical suite: this boundary.
  it("Should show the policy-effective permission option without submitting it", async () => {
    const user = userEvent.setup();
    const allowAll = { id: "allow_all", value_id: "on" };
    seedCursorCatalog(
      { acp_options: [allowAll], policy_excluded_acp_options: [allowAll] },
      {
        acp_options: [
          {
            id: "allow_all",
            label: "Allow all",
            kind: "select",
            current_value_id: "off",
            values: [{ value: "on" }, { value: "off" }],
          },
        ],
      }
    );
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ onContinue: request => sent.push(request) });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await openAdvancedRuntime(user);
    expect(await screen.findByTestId("runtime-selector-option-allow_all")).toHaveValue("off");
    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-continue-submit"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.runtime).not.toHaveProperty("acp_options");
  });

  // Invariant: a catalog refresh cannot silently drop an explicit advanced choice; the refusal
  // preserves the runtime until the operator reselects. Canonical suite: this request boundary.
  it("Should refuse an explicit advanced option the refreshed descriptor removed", async () => {
    const user = userEvent.setup();
    seedCursorCatalog({}, { acp_options: [contextWindowOption] });
    const sent: ContinueSessionRequest[] = [];
    renderDialog({ onContinue: request => sent.push(request) });
    const refusal =
      'This model no longer offers the "Context window" setting you chose. Reselect the model to continue without it.';

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await openAdvancedRuntime(user);
    await user.selectOptions(
      await screen.findByTestId("runtime-selector-option-context_window"),
      "1m"
    );
    await user.keyboard("{Escape}");
    runtimeCatalog.models = runtimeCatalog.models.map(model => ({
      ...model,
      acp_options: [
        { ...contextWindowOption, values: [{ value: "200k" }] },
        { id: "thinking", label: "Thinking", kind: "boolean", current_bool: false },
      ],
    }));
    await user.type(screen.getByTestId("session-continue-message"), "continue");
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(refusal);
    expect(sent).toHaveLength(0);

    // Editing unrelated controls cannot launch without the choice the refusal names.
    await openAdvancedRuntime(user);
    fireEvent.keyDown(await screen.findByTestId("runtime-selector-reasoning-track"), {
      key: "End",
    });
    await user.click(await screen.findByTestId("runtime-selector-option-thinking"));
    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(screen.getByTestId("session-continue-submit-error")).toHaveTextContent(refusal);
    expect(sent).toHaveLength(0);

    await user.click(screen.getByTestId("session-continue-runtime-select"));
    await user.click(await screen.findByRole("option", { name: /Composer/ }));
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("session-continue-submit-error")).not.toBeInTheDocument();
    await user.click(screen.getByTestId("session-continue-submit"));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.runtime).toEqual({
      provider: "cursor-alias",
      model: "composer",
      reasoning_effort: "high",
      speed: "normal",
      acp_options: [{ id: "thinking", bool_value: true }],
    });
  });

  // Invariant: Continue opts in to replacement and reuses the source window.
  // Owner: dialog submission and landing. Suite: SessionContinueDialog.
  it("Should replace the source in its window without a placement choice", async () => {
    const user = userEvent.setup();
    const sent: ContinueSessionRequest[] = [];
    const { openInNewWindow, openInThisWindow, onOpenChange } = renderDialog({
      onContinue: request => sent.push(request),
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    expect(screen.queryByTestId("session-derive-placement-new-window")).not.toBeInTheDocument();
    await user.type(screen.getByTestId("session-continue-message"), "  pick up the store tests ");
    await user.click(screen.getByTestId("session-continue-submit"));

    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledTimes(1));
    expect(openInThisWindow.mock.calls[0]?.[0]).toMatchObject({ id: "sess_continued_child" });
    expect(openInNewWindow).not.toHaveBeenCalled();
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(sent[0]).toMatchObject({
      agent_name: "codex",
      message: "pick up the store tests",
      replace_source: true,
    });
    expect(sent[0]?.idempotency_key).toMatch(/^web-derive-/);
  });

  it("Should open nothing when the recorded child was deleted", async () => {
    const user = userEvent.setup();
    const deleted = deriveResultFixture(continuedSessionFixture(), { child_deleted: true });
    const { openInNewWindow, openInThisWindow } = renderDialog({
      result: { derived: { ...deleted.derived, replayed: true } },
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));

    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "Nothing new was created."
    );
    expect(openInNewWindow).not.toHaveBeenCalled();
    expect(openInThisWindow).not.toHaveBeenCalled();
  });

  it("Should retry with the same idempotency key after a failure", async () => {
    // A 422 can follow the commit (the first message's admission failed after the child
    // exists); a new key on retry would create a second child.
    const user = userEvent.setup();
    const sent: ContinueSessionRequest[] = [];
    renderDialog({
      onContinue: request => sent.push(request),
      result: { status: 422, error: "admit first message failed", code: "model_unavailable" },
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "admit first message failed"
    );
    await user.click(screen.getByTestId("session-continue-submit"));

    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent[1]?.idempotency_key).toBe(sent[0]?.idempotency_key);
  });

  it("Should offer to open the session a post-commit refusal already created", async () => {
    // The daemon created the child, then refused its first message: the error names the child
    // (child_session_id) and the dialog opens it where the operator chose instead of retrying.
    const user = userEvent.setup();
    const child = continuedSessionFixture(source);
    const { openInThisWindow, onOpenChange } = renderDialog({
      result: {
        status: 422,
        error: "provider not authenticated",
        child_session_id: child.id,
      },
      committedChild: child,
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "provider not authenticated"
    );
    expect(screen.getByTestId("session-continue-committed-child")).toHaveTextContent(
      "The new session was already created."
    );
    await user.click(screen.getByTestId("session-continue-open-committed-child"));

    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledTimes(1));
    expect(openInThisWindow.mock.calls[0]?.[0].id).toBe(child.id);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  // Invariant: a post-commit runtime refusal reads as its structured diagnostic, never the
  // daemon's wrapped error chain or the agent's stderr, above the offer to open the child.
  it("Should show a post-commit refusal's diagnostic instead of the raw error chain", async () => {
    const user = userEvent.setup();
    const child = continuedSessionFixture(source);
    renderDialog({
      result: {
        status: 422,
        error:
          'session: admit first message of derived session "sess-x": acp: start failed after ' +
          'session acceptance: acp: model "gone" is unavailable: stderr=INFO connection closed',
        code: "model_unavailable",
        child_session_id: child.id,
        diagnostic: {
          id: "provider.negotiation.model_unavailable",
          code: "model_unavailable",
          category: "provider",
          severity: "error",
          data_freshness: "live",
          title: "Provider configuration is unavailable",
          message: 'acp: model "gone" is unavailable',
        },
      },
      committedChild: child,
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    const refusal = await screen.findByTestId("session-continue-submit-error");
    expect(refusal).toHaveTextContent(
      'Provider configuration is unavailable: acp: model "gone" is unavailable'
    );
    expect(refusal).not.toHaveTextContent("stderr");
    expect(refusal).not.toHaveTextContent("admit first message");
    expect(screen.getByTestId("session-continue-open-committed-child")).toBeEnabled();
  });

  // Invariant: once a refusal named the committed child, that child stays reachable for the
  // rest of the dialog: editing the form (which clears the refusal) and resubmitting the edited
  // request under the same key (an idempotency conflict that names no child) never hide it.
  it("Should keep the committed session reachable through an edit and a conflicting retry", async () => {
    const user = userEvent.setup();
    const child = continuedSessionFixture(source);
    const sent: ContinueSessionRequest[] = [];
    const { openInThisWindow } = renderDialog({
      onContinue: request => sent.push(request),
      result: [
        {
          status: 422,
          error: 'acp: model "gone" is unavailable',
          code: "model_unavailable",
          child_session_id: child.id,
        },
        {
          status: 409,
          error: "idempotency key was used with a different request",
          code: "idempotency_conflict",
        },
      ],
      committedChild: child,
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      'acp: model "gone" is unavailable'
    );

    await user.click(screen.getByTestId("session-continue-agent-select"));
    await user.click(await screen.findByRole("option", { name: /claude/ }));
    expect(screen.queryByTestId("session-continue-submit-error")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-continue-committed-child")).toHaveTextContent(
      "The new session was already created."
    );

    await user.click(screen.getByTestId("session-continue-submit"));
    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      "idempotency key was used with a different request"
    );
    expect(sent).toHaveLength(2);
    expect(sent[1]).toMatchObject({
      agent_name: "claude",
      idempotency_key: sent[0]?.idempotency_key,
    });
    await user.click(screen.getByTestId("session-continue-open-committed-child"));

    await waitFor(() => expect(openInThisWindow).toHaveBeenCalledTimes(1));
    expect(openInThisWindow.mock.calls[0]?.[0].id).toBe(child.id);
  });

  // Invariant: the body scrolls inside the session window, so a refusal (and the committed
  // session it names) is brought into view instead of landing below the fold.
  it("Should bring a post-commit refusal into view when it appears", async () => {
    const user = userEvent.setup();
    // jsdom has no layout, so it implements no scrollIntoView.
    const scrollIntoView = vi.fn();
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
      configurable: true,
      value: scrollIntoView,
    });
    onTestFinished(() => {
      Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
    });
    const child = continuedSessionFixture(source);
    renderDialog({
      result: { status: 422, error: "provider not authenticated", child_session_id: child.id },
      committedChild: child,
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    const outcome = await screen.findByTestId("session-continue-submit-outcome");

    expect(outcome).toContainElement(screen.getByTestId("session-continue-open-committed-child"));
    expect(scrollIntoView.mock.contexts).toContain(outcome);
    expect(scrollIntoView).toHaveBeenCalledWith({ block: "nearest" });
  });

  it("Should offer no committed session for a refusal before the commit", async () => {
    const user = userEvent.setup();
    renderDialog({ result: { status: 409, error: "route_not_found", code: "route_not_found" } });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));
    await screen.findByTestId("session-continue-submit-error");
    expect(screen.queryByTestId("session-continue-committed-child")).not.toBeInTheDocument();
  });

  it("Should show the daemon's refusal verbatim", async () => {
    const user = userEvent.setup();
    const { openInNewWindow, openInThisWindow } = renderDialog({
      result: { status: 404, error: 'no agent named "codex"', code: "agent_not_found" },
    });

    await waitFor(() => expect(screen.getByTestId("session-continue-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-continue-submit"));

    expect(await screen.findByTestId("session-continue-submit-error")).toHaveTextContent(
      'no agent named "codex"'
    );
    expect(openInNewWindow).not.toHaveBeenCalled();
    expect(openInThisWindow).not.toHaveBeenCalled();
  });
});

// Invariant: a value equal to the runtime the daemon fills omitted values from stays omitted, and
// any other value travels. A side chat on the parent's agent fills them from the parent's runtime,
// so a choice equal to the agent default but not to the parent's still travels.
// Owning layer: the shared runtime resolver both Continue and the side chat draft send through.
describe("Continue runtime baseline", () => {
  const thinkingModel: RuntimeModelOption = {
    id: "gpt-6-astra",
    provider: "codex",
    name: "GPT-6-Astra",
    efforts: ["high"],
    availability: "live",
    curated: true,
    acp_options: [{ id: "thinking", label: "Thinking", kind: "boolean", current_bool: false }],
  };
  const agent = {
    ...deriveAgentsFixture[0]!,
    effective_runtime: {
      provider: "codex",
      model: "gpt-6-astra",
      reasoning_effort: "high",
      speed: "normal",
      acp_options: [{ id: "thinking", bool_value: false }],
      sources: { provider: "agent", model: "agent", reasoning_effort: "agent", speed: "agent" },
    },
  } as AgentPayload;
  const thinking = (on: boolean): RuntimeSelectorValue => ({
    provider: "codex",
    model: "gpt-6-astra",
    reasoning_effort: "high",
    acp_options: [{ id: "thinking", bool_value: on }],
  });

  it.each<[string, RuntimeSelectorValue | undefined, RuntimeACPOptionSelection[] | undefined]>([
    ["the agent's runtime", undefined, undefined],
    ["a parent runtime with thinking on", thinking(true), [{ id: "thinking", bool_value: false }]],
  ])("Should send thinking off only when it differs from %s", (_label, baseline, acpOptions) => {
    const selection = resolveSessionContinueRuntime({
      agent,
      override: { value: thinking(false), speed: "normal" },
      models: [thinkingModel],
      providers: [{ id: "codex", name: "Codex", runtime_provider: "codex" }],
      route: SESSION_CONTINUE_DEFAULT_ROUTE,
      ...(baseline ? { baseline } : {}),
    });

    expect(selection.error).toBeNull();
    expect(selection.request?.acp_options).toEqual(acpOptions);
  });
});
