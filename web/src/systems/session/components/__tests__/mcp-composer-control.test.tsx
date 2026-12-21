import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@compozy/i18n/react";
import { UIProvider } from "@compozy/ui";

import { mcpPanelAnchor } from "@/systems/settings";

import {
  sessionMCPAllReadyFixture,
  sessionMCPFailedFixture,
  sessionMCPFixture,
  sessionMCPLimitedFixture,
  sessionMCPNeedsSignInFixture,
  sessionMCPPendingFixture,
  sessionMCPReloadFailedFixture,
  sessionMCPRowFixture,
  sessionMCPRuntimeOffFixture,
  sessionMCPSummaryFixture,
  sessionMCPWaitingFixture,
} from "../../mocks/session-mcp-fixtures";
import {
  fetchSessionMCP,
  type SessionMCPHostedServer,
  type SessionMCPResponse,
} from "../../adapters/session-mcp-api";
import type { SessionMCPActions } from "../../hooks/use-session-mcp-actions";
import type { SessionPayload } from "../../types";
import { MCPComposerControl } from "../mcp-composer-control";
import { SessionComposerMCP } from "../session-composer-mcp";
import { SessionComposerMCPPanels } from "../session-composer-mcp-panels";

const boundary = vi.hoisted(() => ({ navigate: vi.fn() }));

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => boundary.navigate,
}));

vi.mock("../../adapters/session-mcp-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-mcp-api")>()),
  fetchSessionMCP: vi.fn(async () => sessionMCPAllReadyFixture),
}));

// Suite: composer MCP control (spec mcp-extension-hot-activation, `_uiux.md` S3).
// Invariant: the control appears only for a session whose payload carries an MCP summary; its
// popover lists what the session can use in one vocabulary (N tools · Sign in · Review · Not
// working · Off), offers the one action a row needs with the button its panel opens beside, keeps
// the coding agent's own servers folded, and never calls a server ready without a status read.
// Owning layer: session presentational components (props in, callbacks out). Canonical suite: this file.
function renderControl(props: Partial<Parameters<typeof MCPComposerControl>[0]> = {}) {
  return render(
    <UIProvider>
      <MCPComposerControl
        summary={sessionMCPSummaryFixture(sessionMCPAllReadyFixture)}
        data={null}
        {...props}
      />
    </UIProvider>
  );
}

describe("MCPComposerControl", () => {
  it("Should show the reason for an off server without offering repair", async () => {
    const user = userEvent.setup();
    const data = sessionMCPFixture({
      compozy: [
        sessionMCPRowFixture({ name: "echo", state: "off", reason: "Turned off in CompozyOS" }),
      ],
    });
    renderControl({ summary: sessionMCPSummaryFixture(data), data });
    await user.click(screen.getByTestId("composer-mcp-button"));

    const row = within(screen.getByTestId("composer-mcp-echo"));
    await waitFor(() => expect(row.getByText("Off")).toBeVisible());
    expect(row.getByText("Turned off in CompozyOS")).toBeVisible();
    expect(row.queryByRole("button")).not.toBeInTheDocument();
  });

  it("UT-W08: Should render nothing for a session without an MCP summary", () => {
    renderControl({ summary: null, data: sessionMCPAllReadyFixture });
    expect(screen.queryByTestId("composer-mcp-button")).not.toBeInTheDocument();
  });

  it("Should put rows that need the operator first and hand their action to the owner", async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    const onOpenChange = vi.fn();
    renderControl({
      summary: sessionMCPSummaryFixture(sessionMCPNeedsSignInFixture),
      data: sessionMCPNeedsSignInFixture,
      onAction,
      onOpenChange,
    });

    const trigger = screen.getByRole("button", { name: "MCP servers: 3 ready, 1 need you" });
    // Icon-only: the counts live in the name, and the attention dot stands in for the old warning tint.
    expect(trigger.textContent).toBe("");
    expect(screen.getByTestId("composer-mcp-attention")).toBeInTheDocument();
    expect(screen.queryByTestId("composer-mcp-pending")).not.toBeInTheDocument();
    await user.click(trigger);
    expect(onOpenChange).toHaveBeenLastCalledWith(true);

    const rows = screen.getAllByTestId(/^composer-mcp-(notion|linear|github-local|grafana)$/);
    expect(rows[0]).toHaveAttribute("data-testid", "composer-mcp-notion");
    const notion = screen.getByTestId("composer-mcp-notion");
    expect(notion).toHaveAttribute("data-state", "needs_sign_in");
    expect(
      within(notion).queryByRole("button", { name: /is not working/ })
    ).not.toBeInTheDocument();
    const signIn = within(notion).getByRole("button", { name: "Sign in notion" });
    expect(screen.getByTestId("composer-mcp-linear")).toHaveTextContent("23 tools");
    await user.click(signIn);
    // The pressed button travels with the action: the sign-in panel opens beside it.
    expect(onAction).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ name: "notion", state: "needs_sign_in" }),
      "sign_in",
      signIn
    );
  });

  it("Should offer Review for a waiting project server and Not working for a failed one", async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    const data = sessionMCPFixture({
      compozy: [
        ...sessionMCPWaitingFixture.compozy_servers.slice(0, 1),
        ...sessionMCPFailedFixture.compozy_servers,
      ],
    });
    renderControl({ summary: sessionMCPSummaryFixture(data), data, onAction, defaultOpen: true });

    const review = within(screen.getByTestId("composer-mcp-sentry")).getByRole("button", {
      name: "Review sentry",
    });
    await user.click(review);
    expect(onAction).toHaveBeenLastCalledWith(
      expect.objectContaining({ name: "sentry" }),
      "allow",
      review
    );
    const failed = within(screen.getByTestId("composer-mcp-pagerduty")).getByRole("button", {
      name: "pagerduty is not working",
    });
    expect(failed).toHaveTextContent("Not working");
    await user.click(failed);
    expect(onAction).toHaveBeenLastCalledWith(
      expect.objectContaining({ name: "pagerduty" }),
      "check",
      failed
    );
  });

  it("Should fold the coding agent's own servers and the parent's limits behind closed rows", async () => {
    const user = userEvent.setup();
    const onManage = vi.fn();
    renderControl({
      summary: sessionMCPSummaryFixture(sessionMCPLimitedFixture),
      data: sessionMCPLimitedFixture,
      defaultOpen: true,
      onManage,
    });

    expect(screen.queryByTestId("composer-mcp-context7")).not.toBeInTheDocument();
    const runtime = screen.getByTestId("composer-mcp-runtime-toggle");
    expect(runtime).toHaveTextContent("Claude Code's own servers");
    expect(runtime).toHaveAttribute("aria-expanded", "false");
    await user.click(runtime);
    expect(await screen.findByTestId("composer-mcp-context7")).toBeInTheDocument();
    expect(
      screen.getByText("Claude Code loads these by itself. Change them in Claude Code.")
    ).toBeInTheDocument();

    expect(screen.queryByTestId("composer-mcp-grafana")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Off in this session (2)" }));
    expect(await screen.findByTestId("composer-mcp-grafana")).toHaveTextContent("Off");

    await user.click(screen.getByRole("button", { name: "Manage MCP servers in Settings" }));
    expect(onManage).toHaveBeenCalledOnce();
  });

  it("Should say the coding agent's own servers are turned off for CompozyOS sessions", async () => {
    const user = userEvent.setup();
    renderControl({ data: sessionMCPRuntimeOffFixture, defaultOpen: true });

    const runtime = screen.getByTestId("composer-mcp-runtime-toggle");
    expect(runtime).toHaveTextContent("Off");
    await user.click(runtime);
    expect(
      await screen.findByText("Turned off for CompozyOS sessions. Turn them on in Settings.")
    ).toBeInTheDocument();
  });

  it("Should keep a pending change visible and named while a server also needs the operator", () => {
    renderControl({
      summary: { ...sessionMCPSummaryFixture(sessionMCPNeedsSignInFixture), pending_reload: true },
    });

    expect(
      screen.getByRole("button", {
        name: "MCP servers: 3 ready, 1 need you, changes apply on your next message",
      })
    ).toBeInTheDocument();
    expect(screen.getByTestId("composer-mcp-attention")).toBeInTheDocument();
    expect(screen.getByTestId("composer-mcp-pending")).toBeInTheDocument();
  });

  it("Should name a failed reload and the change still waiting for the next message", () => {
    renderControl({
      summary: sessionMCPSummaryFixture(sessionMCPReloadFailedFixture),
      data: sessionMCPReloadFailedFixture,
    });

    expect(
      screen.getByRole("button", {
        name: /, couldn't start with the new servers, changes apply on your next message$/,
      })
    ).toBeInTheDocument();
    expect(screen.getByTestId("composer-mcp-attention")).toBeInTheDocument();
    expect(screen.getByTestId("composer-mcp-pending")).toBeInTheDocument();
  });

  it("Should promise the next message only while a pending change has not failed", () => {
    const { unmount } = renderControl({
      summary: sessionMCPSummaryFixture(sessionMCPPendingFixture),
      data: sessionMCPPendingFixture,
      defaultOpen: true,
    });
    expect(screen.getByText("Updates on your next message")).toBeInTheDocument();
    expect(screen.getByTestId("composer-mcp-sentry")).toHaveTextContent("Next message");
    unmount();

    renderControl({
      summary: sessionMCPSummaryFixture(sessionMCPReloadFailedFixture),
      data: sessionMCPReloadFailedFixture,
      defaultOpen: true,
    });
    expect(screen.queryByText("Updates on your next message")).not.toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Claude Code couldn't start with the new servers. Your message wasn't sent"
    );
  });

  it("Should not promise the next message in the open header while its read records a failed reload", () => {
    // The session summary refreshed first and has nothing pending, while the cached MCP read the
    // rows come from still records the pending change and its failed reload.
    renderControl({
      summary: {
        ...sessionMCPSummaryFixture(sessionMCPReloadFailedFixture),
        pending_reload: false,
      },
      data: sessionMCPReloadFailedFixture,
      defaultOpen: true,
    });

    expect(screen.queryByText("Updates on your next message")).not.toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Claude Code couldn't start with the new servers. Your message wasn't sent"
    );
  });

  it("Should clear a failed reload from the closed trigger once the change has applied", () => {
    // A later reload applied: the summary has nothing pending, while the read cached before it
    // still records the failure.
    renderControl({
      summary: {
        ...sessionMCPSummaryFixture(sessionMCPReloadFailedFixture),
        pending_reload: false,
      },
      data: sessionMCPReloadFailedFixture,
    });

    expect(screen.getByRole("button", { name: "MCP servers: 3 ready" })).toBeInTheDocument();
    expect(screen.queryByTestId("composer-mcp-attention")).not.toBeInTheDocument();
    expect(screen.queryByTestId("composer-mcp-pending")).not.toBeInTheDocument();
  });

  it("UT-W09: Should keep the last rows as out of date when a reread fails", async () => {
    const user = userEvent.setup();
    renderControl({ data: sessionMCPAllReadyFixture, failed: true });

    await user.click(screen.getByTestId("composer-mcp-button"));

    expect(screen.getByText("May be out of date")).toBeInTheDocument();
    expect(screen.getByTestId("composer-mcp-linear")).toHaveTextContent("23 tools");
  });

  it("UT-W09: Should call nothing ready when the first status read fails", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    renderControl({ data: null, failed: true, onRetry });

    await user.click(screen.getByTestId("composer-mcp-button"));

    expect(screen.getByText("Couldn't load MCP servers.")).toBeInTheDocument();
    expect(screen.queryByText(/tools?$/)).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});

// Suite: the composer's row panels (`SessionComposerMCPPanels`), fed a stubbed actions hook.
// Invariant: each row state opens its own panel beside its row — sign-in for a server that needs
// it, the allow review for a waiting project server, and why it is not working with Check again
// — and Check again acts on that server's full identity.
function panelActions(overrides: Partial<SessionMCPActions> = {}): SessionMCPActions {
  return {
    panel: null,
    panelAllowing: false,
    panelChecking: false,
    panelStillFailing: false,
    allow: vi.fn(),
    check: vi.fn(),
    closePanel: vi.fn(),
    authorization: {
      authorize: { phase: "idle", anchor: null, cancel: vi.fn() },
      server: null,
    },
    ...overrides,
  } as unknown as SessionMCPActions;
}

function rowButton(): HTMLElement {
  const row = document.createElement("li");
  const button = document.createElement("button");
  row.append(button);
  document.body.append(row);
  return button;
}

function renderPanels(actions: SessionMCPActions) {
  return render(
    <UIProvider>
      <SessionComposerMCPPanels actions={actions} onOpenSettings={vi.fn()} />
    </UIProvider>
  );
}

describe("SessionComposerMCPPanels", () => {
  it("Should open the sign-in panel beside a row that needs sign-in", () => {
    const row = sessionMCPNeedsSignInFixture.compozy_servers[0]!;
    renderPanels(
      panelActions({
        authorization: {
          authorize: {
            phase: "waiting",
            server: row.name,
            begin: { authorization_url: "https://auth.notion.so/authorize" },
            anchor: mcpPanelAnchor(rowButton()),
            mode: "automatic",
            approvedScopes: [],
            error: null,
            cancel: vi.fn(),
          },
          server: null,
        },
      } as unknown as Partial<SessionMCPActions>)
    );

    const panel = screen.getByRole("dialog", { name: `Sign in to ${row.name}` });
    expect(within(panel).getByTestId("mcp-sign-in-panel")).toHaveAttribute("data-phase", "waiting");
    expect(screen.queryByTestId("mcp-issue-panel")).not.toBeInTheDocument();
  });

  it("Should review a waiting project server with what it runs before Allow", () => {
    const row = sessionMCPWaitingFixture.compozy_servers[0]!;
    renderPanels(
      panelActions({
        panel: {
          kind: "allow",
          target: { name: row.name, owner: row.owner },
          row,
          anchor: mcpPanelAnchor(rowButton()),
        },
      })
    );

    const panel = screen.getByRole("dialog", { name: `Allow ${row.name}?` });
    expect(within(panel).getByTestId("mcp-allow-panel-launch")).toHaveTextContent(
      "npx -y @sentry/mcp-server"
    );
  });

  it.each(["auth", "response_too_large", "schema", "transport", "timeout", undefined])(
    "Should use the failure class %s instead of the server text for key advice",
    async failureClass => {
      const row = {
        ...sessionMCPFailedFixture.compozy_servers[0]!,
        transport: "http",
        failure_class: failureClass,
        reason: "The response mentioned a key",
      };
      renderPanels(
        panelActions({
          panel: {
            kind: "check",
            target: { name: row.name, owner: row.owner },
            row,
            anchor: mcpPanelAnchor(rowButton()),
          },
        })
      );
      const panel = screen.getByTestId("mcp-issue-panel");
      await waitFor(() => expect(panel).toBeVisible());
      expect(within(panel).queryByText(/its key is set/) !== null).toBe(failureClass === "auth");
      if (failureClass === "response_too_large") {
        expect(within(panel).getByText(/number of tools/)).toBeVisible();
      }
    }
  );

  it("Should say a failing server still fails and check it again by name and owner", async () => {
    const user = userEvent.setup();
    const row = { ...sessionMCPFailedFixture.compozy_servers[0]!, owner: "extension:ops" };
    const check = vi.fn();
    renderPanels(
      panelActions({
        panel: {
          kind: "check",
          target: { name: row.name, owner: row.owner },
          row,
          anchor: mcpPanelAnchor(rowButton()),
        },
        panelStillFailing: true,
        check,
      })
    );

    const panel = screen.getByRole("dialog", { name: `${row.name} isn't working` });
    expect(within(panel).getByTestId("mcp-issue-panel-still")).toBeInTheDocument();
    await user.click(within(panel).getByTestId("mcp-issue-panel-check"));
    expect(check).toHaveBeenCalledExactlyOnceWith({ name: row.name, owner: "extension:ops" });
  });

  it.each([
    { transport: "stdio", advised: true },
    { transport: "http", advised: false },
  ])(
    "Should advise checking the local command only for a $transport server that runs here: $advised",
    ({ transport, advised }) => {
      const row = { ...sessionMCPFailedFixture.compozy_servers[0]!, transport };
      renderPanels(
        panelActions({
          panel: {
            kind: "check",
            target: { name: row.name, owner: row.owner },
            row,
            anchor: mcpPanelAnchor(rowButton()),
          },
        })
      );

      const panel = screen.getByRole("dialog", { name: `${row.name} isn't working` });
      const advice = within(panel).queryByText("Make sure its command runs on this computer.");
      expect(advice !== null).toBe(advised);
    }
  );
});

// Suite: the composer's MCP control as the session composer mounts it (`SessionComposerMCP`), with
// the router and the session MCP read stubbed at their boundaries.
// Invariant: leaving for Settings closes the popover, so it never stays on screen detached from a
// composer that Settings has replaced.
describe("SessionComposerMCP", () => {
  it("Should close the popover when Manage in Settings opens Settings", async () => {
    const user = userEvent.setup();
    const session = {
      id: "sess-1",
      agent_name: "coder",
      workspace_id: "ws_alpha",
      state: "active",
      mcp_summary: sessionMCPSummaryFixture(sessionMCPAllReadyFixture),
    } as SessionPayload;
    render(
      <QueryClientProvider client={new QueryClient()}>
        <UIProvider>
          <SessionComposerMCP session={session} />
        </UIProvider>
      </QueryClientProvider>
    );

    await user.click(screen.getByTestId("composer-mcp-button"));
    expect(await screen.findByTestId("composer-mcp-popover")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Manage MCP servers in Settings" }));

    expect(boundary.navigate).toHaveBeenCalledExactlyOnceWith({ to: "/settings/mcp" });
    await waitFor(() =>
      expect(screen.queryByTestId("composer-mcp-popover")).not.toBeInTheDocument()
    );
  });
});

// The daemon orders receipts and reports. The composer must preserve each authoritative
// snapshot, including changes that affect neither the usable count nor the attention count.
function hostedServer(
  source: string,
  fields: Partial<SessionMCPHostedServer> = {}
): SessionMCPHostedServer {
  return {
    source,
    name: source === "compozy" ? "compozy-hosted-tools" : source.replaceAll("-", "_"),
    owner: source === "compozy" ? "" : "manual",
    state: "connected",
    listed_tools: 8,
    overflow_tools: 0,
    reason_code: "",
    reason: "",
    ...fields,
  };
}

function hostedRead(
  servers: SessionMCPHostedServer[],
  catalogTools = 0,
  exposure: "catalog" | "per_source" = "per_source"
): SessionMCPResponse {
  const compozy = servers
    .filter(row => row.owner)
    .map(row => sessionMCPRowFixture({ name: row.source, owner: row.owner }));
  return {
    ...sessionMCPFixture({ compozy, runtimeServers: [] }),
    attention: servers.filter(row => ["failed", "rejected", "not_connected"].includes(row.state))
      .length,
    hosted: { exposure, catalog_tools: catalogTools, servers },
  };
}

function hostedControl(data: SessionMCPResponse, locale: "en" | "pt-BR" = "en") {
  return (
    <LocaleProvider locale={locale}>
      <UIProvider>
        <MCPComposerControl summary={sessionMCPSummaryFixture(data)} data={data} defaultOpen />
      </UIProvider>
    </LocaleProvider>
  );
}

function renderHostedSession(data: SessionMCPResponse) {
  const client = new QueryClient();
  const read = vi.mocked(fetchSessionMCP).mockResolvedValueOnce(data);
  function composer(snapshot: SessionMCPResponse, revision: number) {
    const session = {
      id: data.session_id,
      agent_name: "coder",
      workspace_id: "ws_alpha",
      state: "active",
      mcp_summary: { ...sessionMCPSummaryFixture(snapshot), hosted_revision: revision },
    } as SessionPayload;
    return (
      <QueryClientProvider client={client}>
        <UIProvider>
          <SessionComposerMCP session={session} />
        </UIProvider>
      </QueryClientProvider>
    );
  }
  const { rerender } = render(composer(data, 1));
  return (snapshot: SessionMCPResponse, revision: number) => {
    read.mockResolvedValueOnce(snapshot);
    rerender(composer(snapshot, revision));
  };
}

describe("Hosted MCP delivery in the composer", () => {
  it("UT-045, UT-077: joins by source and owner and translates an open issue in place", async () => {
    const user = userEvent.setup();
    const data = hostedRead(
      [
        hostedServer("github"),
        hostedServer("github", { name: "github_2", owner: "extension:acme", state: "waiting" }),
        hostedServer("worqio-staging", { state: "not_connected", reason_code: "not_read" }),
        hostedServer("heygen", {
          state: "rejected",
          reason_code: "runtime_rejected",
          reason: "request timed out after 30s",
        }),
        hostedServer("magnific", {
          state: "failed",
          reason_code: "daemon_failed",
          listed_tools: 0,
        }),
        hostedServer("bigcatalog", { listed_tools: 2048, overflow_tools: 52 }),
      ],
      543
    );
    const { rerender } = render(hostedControl(data));
    const github = screen.getAllByTestId("composer-mcp-github");
    expect(github[0]).toHaveTextContent("8 tools");
    expect(github[1]).toHaveTextContent("Connecting");
    expect(screen.getByTestId("composer-mcp-worqio-staging")).toHaveTextContent("Not connected");
    expect(screen.getByTestId("composer-mcp-magnific")).toHaveTextContent("Failed");
    expect(screen.getByTestId("composer-mcp-bigcatalog")).toHaveTextContent(
      "Lists 2,048 tools. 52 more work through compozy__tool_call."
    );
    const button = screen.getByRole("button", { name: "heygen: Refused by the runtime" });
    await user.click(button);
    const panel = await screen.findByTestId("mcp-issue-panel");
    expect(panel).toHaveTextContent("Refused by the runtime");
    expect(panel).toHaveTextContent("request timed out after 30s");
    expect(within(panel).queryByRole("button", { name: "Check again" })).toBeNull();
    rerender(hostedControl(data, "pt-BR"));
    expect(screen.getByTestId("mcp-issue-panel")).toBe(panel);
    expect(panel).toHaveTextContent("Recusado pelo runtime");
    expect(panel).toHaveTextContent("request timed out after 30s");
    expect(button).toHaveAccessibleName("heygen: Recusado pelo runtime");
    expect(github[1]).toHaveTextContent("Conectando");
    expect(screen.getByTestId("composer-mcp-worqio-staging")).toHaveTextContent("Não conectado");
    expect(screen.getByTestId("composer-mcp-magnific")).toHaveTextContent("Falhou");
    expect(screen.getByTestId("composer-mcp-bigcatalog")).toHaveTextContent(
      "Lista 2.048 ferramentas. Mais 52 funcionam via compozy__tool_call."
    );
  });

  it("UT-045: omits pending builtin tools and keeps catalog operators on daemon status", () => {
    const data = hostedRead([hostedServer("compozy", { state: "waiting" })], 2039, "catalog");
    render(
      hostedControl({
        ...data,
        compozy_servers: [sessionMCPRowFixture({ name: "compozy", owner: "manual" })],
      })
    );
    expect(screen.queryByText("CompozyOS tools")).toBeNull();
    expect(screen.getByTestId("composer-mcp-compozy")).toHaveTextContent("8 tools");
    expect(screen.queryByText("Connecting")).toBeNull();
  });

  it("UT-075: preserves daemon rows with a null hosted block", () => {
    render(hostedControl({ ...sessionMCPFailedFixture, hosted: null }));
    expect(screen.getByTestId("composer-mcp-pagerduty")).toHaveTextContent("Not working");
    expect(screen.getByTestId("composer-mcp-linear")).toHaveTextContent("23 tools");
    expect(screen.queryByText("CompozyOS tools")).toBeNull();
  });

  it("UT-075, UT-076: rereads an equal-count revision after delivery", async () => {
    const user = userEvent.setup();
    const advance = renderHostedSession(hostedRead([hostedServer("github", { state: "waiting" })]));
    await user.click(screen.getByTestId("composer-mcp-button"));
    expect(await screen.findByText("Connecting")).toBeInTheDocument();
    expect(screen.queryByText("8 tools")).toBeNull();
    advance(hostedRead([hostedServer("github")]), 2);
    expect(await screen.findByText("8 tools")).toBeInTheDocument();
    expect(screen.queryByText("Connecting")).toBeNull();
  });

  it("UT-045, UT-076: removes a lazy catalog issue on late delivery", async () => {
    const user = userEvent.setup();
    const advance = renderHostedSession(
      hostedRead(
        [hostedServer("compozy", { state: "not_connected", reason_code: "not_read" })],
        0,
        "catalog"
      )
    );
    await user.click(screen.getByTestId("composer-mcp-button"));
    await user.click(await screen.findByRole("button", { name: "CompozyOS tools: Not connected" }));
    expect(
      await screen.findByText("The runtime did not read this server's tools.")
    ).toBeInTheDocument();
    advance(hostedRead([hostedServer("compozy")], 0, "catalog"), 2);
    await waitFor(() => expect(screen.queryByText("CompozyOS tools")).toBeNull());
    expect(screen.queryByTestId("mcp-issue-panel")).toBeNull();
    expect(screen.getByTestId("composer-mcp-popover")).toBeInTheDocument();
  });

  it("UT-076, UT-077: shows a hosted-only skip and preserves the runtime report", async () => {
    const user = userEvent.setup();
    const data = hostedRead([
      hostedServer("compozy", {
        state: "rejected",
        reason_code: "runtime_skipped",
        reason: "Codex already defines this server.",
      }),
    ]);
    const { rerender } = render(hostedControl(data));
    expect(screen.getByTestId("composer-mcp-attention")).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: "CompozyOS tools: Refused by the runtime" })
    );
    expect(
      await screen.findByText("The runtime has its own server with this name.")
    ).toBeInTheDocument();
    rerender(hostedControl(data, "pt-BR"));
    expect(screen.getByText("Ferramentas do CompozyOS")).toBeInTheDocument();
    expect(screen.getByText("O runtime já tem um servidor com esse nome.")).toBeInTheDocument();
    expect(screen.getByText("Codex already defines this server.")).toBeInTheDocument();
  });

  it.each([
    [
      0,
      52,
      "52 more are not available in this session.",
      "Mais 52 estão indisponíveis nesta sessão.",
    ],
    [0, 1, "1 more is not available in this session.", "Mais 1 está indisponível nesta sessão."],
    [
      52,
      52,
      "52 more work through compozy__tool_call.",
      "Mais 52 funcionam via compozy__tool_call.",
    ],
    [1, 1, "1 more works through compozy__tool_call.", "Mais 1 funciona via compozy__tool_call."],
  ] as const)(
    "UT-076, UT-077: shows builtin overflow with catalog %i and overflow %i",
    (catalog, overflow, en, pt) => {
      const data = hostedRead(
        [hostedServer("compozy", { listed_tools: 2048, overflow_tools: overflow })],
        catalog
      );
      const { rerender } = render(hostedControl(data));
      expect(screen.getByTestId("composer-mcp-button")).toBeInTheDocument();
      expect(screen.queryByTestId("composer-mcp-attention")).toBeNull();
      expect(screen.getByText("CompozyOS tools")).toBeInTheDocument();
      expect(screen.getByText(`Lists 2,048 tools. ${en}`)).toBeInTheDocument();
      rerender(hostedControl(data, "pt-BR"));
      expect(screen.getByText(`Lista 2.048 ferramentas. ${pt}`)).toBeInTheDocument();
    }
  );

  it("UT-074, UT-080: retains the reported failures until reload and then clears the issue", async () => {
    const user = userEvent.setup();
    const failure = { state: "failed", reason_code: "daemon_failed", listed_tools: 0 } as const;
    const failed = hostedRead([
      hostedServer("registration", failure),
      hostedServer("projection", failure),
      hostedServer("refused", {
        state: "rejected",
        reason_code: "runtime_rejected",
        reason: "Access denied",
      }),
    ]);
    const advance = renderHostedSession(failed);
    await user.click(screen.getByRole("button", { name: "MCP servers: 3 ready, 3 need you" }));
    await user.click(await screen.findByRole("button", { name: "registration: Failed" }));
    expect(
      await screen.findByText(
        "CompozyOS could not serve this server's tools. It tries again at the next reload."
      )
    ).toBeInTheDocument();
    expect(screen.queryByTestId("mcp-issue-panel-check")).toBeNull();
    expect(screen.getByTestId("composer-mcp-projection")).toHaveTextContent("Failed");
    expect(screen.getByTestId("composer-mcp-refused")).toHaveTextContent("Refused by the runtime");
    // A later startup report and timeout do not replace the higher-priority states.
    advance({ ...failed, pending_reload: true }, 2);
    expect(await screen.findByText("Updates on your next message")).toBeInTheDocument();
    expect(screen.getByTestId("mcp-issue-panel")).toHaveTextContent("registration: Failed");
    expect(screen.getByTestId("composer-mcp-refused")).toHaveTextContent("Refused by the runtime");
    advance(
      hostedRead(
        ["registration", "projection", "refused"].map(name =>
          hostedServer(name, { state: "waiting" })
        )
      ),
      3
    );
    await waitFor(() => expect(screen.getAllByText("Connecting")).toHaveLength(3));
    expect(screen.queryByTestId("mcp-issue-panel")).toBeNull();
  });
});
