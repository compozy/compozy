import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { AgentMCPAddDialog } from "../agent-mcp-add-dialog";
import { render, screen, fireEvent, within } from "@testing-library/react";
import { describe, expect, it, vi, beforeAll, afterEach, afterAll } from "vitest";

import { AgentMcpServersPanel } from "../agent-mcp-servers-panel";
import type { AgentPayload } from "../../types";
import type { ServerInput } from "../../hooks/use-agent-mcp-add-dialog";
import { mcpManagementServerFixtures } from "@/systems/settings/mocks/fixtures";

const agentWithMcp: AgentPayload = {
  label: "Coder",
  kind: "on_demand",
  resolved_appearance: {
    version: 1,
    avatar: "generated",
    seed: "coder",
    generation: 1,
    color: "#7c5cff",
  },
  name: "coder",
  provider: "claude",
  prompt: "x",
  definition_digest: "d".repeat(64),
  origin: "workspace",
  mcp_servers: [
    {
      name: "github",
      transport: "stdio",
      command: "npx",
      env: {
        GITHUB_API_URL: "https://api.github.com",
      },
      secret_env: {
        GITHUB_TOKEN: "ghp_should_never_render",
      },
    },
  ],
};

describe("AgentMcpServersPanel", () => {
  it("Should render MCP key names only and never secret values", () => {
    render(<AgentMcpServersPanel agent={agentWithMcp} />);

    expect(screen.getByTestId("agent-mcp-row-github")).toHaveAttribute("data-slot", "listing-row");
    expect(screen.getByText("GITHUB_API_URL")).toBeInTheDocument();
    expect(screen.getByText("GITHUB_TOKEN")).toBeInTheDocument();
    expect(screen.queryByText("https://api.github.com")).not.toBeInTheDocument();
    expect(screen.queryByText("ghp_should_never_render")).not.toBeInTheDocument();
    expect(screen.getByTestId("agent-mcp-transport-github")).toHaveTextContent("stdio");
  });

  it("Should render empty state when no MCP servers are declared", () => {
    render(
      <AgentMcpServersPanel
        agent={{
          label: "Coder",
          kind: "on_demand",
          resolved_appearance: {
            version: 1,
            avatar: "generated",
            seed: "coder",
            generation: 1,
            color: "#7c5cff",
          },
          name: "coder",
          provider: "claude",
          prompt: "x",
          definition_digest: "d".repeat(64),
          origin: "global",
          mcp_servers: [],
        }}
      />
    );
    expect(screen.getByTestId("agent-mcp-empty")).toBeInTheDocument();
  });
  it("Should offer attachment only for editable agents and surface a broken reference", () => {
    const onAdd = vi.fn();
    const { rerender } = render(
      <AgentMcpServersPanel
        agent={{
          ...agentWithMcp,
          mcp_servers: [{ name: "missing", reference: true, broken_reference: true }],
        }}
        readOnly={false}
        onAdd={onAdd}
      />
    );
    expect(screen.getByText("Broken reference")).toBeInTheDocument();
    screen.getByRole("button", { name: "Add MCP server" }).click();
    expect(onAdd).toHaveBeenCalledOnce();
    rerender(<AgentMcpServersPanel agent={agentWithMcp} readOnly onAdd={onAdd} />);
    expect(screen.queryByRole("button", { name: "Add MCP server" })).not.toBeInTheDocument();
  });
  it("Should offer removal for a saved broken reference only on supported daemons", () => {
    const remove = vi.fn();
    const agent = {
      ...agentWithMcp,
      can_remove_mcp_servers: true,
      mcp_servers: [{ name: "missing", reference: true, broken_reference: true }],
    };
    const { rerender } = render(
      <AgentMcpServersPanel agent={agent} readOnly={false} onRemoveSaved={remove} />
    );
    fireEvent.click(screen.getByRole("button", { name: "Remove MCP server missing" }));
    expect(remove).toHaveBeenCalledWith("missing");
    rerender(
      <AgentMcpServersPanel
        agent={{ ...agent, can_remove_mcp_servers: false }}
        readOnly={false}
        onRemoveSaved={remove}
      />
    );
    expect(
      screen.queryByRole("button", { name: "Remove MCP server missing" })
    ).not.toBeInTheDocument();
  });

  it("Should remove a pending addition without offering removal for saved connections", () => {
    const remove = vi.fn();
    const { rerender } = render(
      <AgentMcpServersPanel
        agent={{
          ...agentWithMcp,
          mcp_servers: [...(agentWithMcp.mcp_servers ?? []), { name: "pending", reference: true }],
        }}
        readOnly={false}
        pendingNames={["pending"]}
        onRemovePending={remove}
      />
    );
    screen.getByRole("button", { name: "Remove pending pending" }).click();
    expect(remove).toHaveBeenCalledWith("pending");
    expect(screen.queryByRole("button", { name: "Remove pending github" })).not.toBeInTheDocument();
    rerender(
      <AgentMcpServersPanel
        agent={{ ...agentWithMcp, mcp_servers: [{ name: "pending", reference: true }] }}
        readOnly
        pendingNames={["pending"]}
        onRemovePending={remove}
      />
    );
    expect(
      screen.queryByRole("button", { name: "Remove pending pending" })
    ).not.toBeInTheDocument();
    expect(remove).toHaveBeenCalledOnce();
  });
});

// The MCP attachment editor owns transport-dependent validation and lossless
// credential entry. HTTP is the only substituted boundary.
const server = setupServer(
  http.get("*/api/settings/mcp-servers", () => HttpResponse.json({ mcp_servers: [] })),
  http.get("*/api/vault/secrets", () => HttpResponse.json({ secrets: [] }))
);
beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

function renderAddDialog({
  agent = { ...agentWithMcp, mcp_servers: [] },
  additions = [],
}: { agent?: AgentPayload; additions?: ServerInput[] } = {}) {
  const onSave = vi.fn();
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <AgentMCPAddDialog agent={agent} additions={additions} onSave={onSave} onClose={vi.fn()} />
    </QueryClientProvider>
  );
  return onSave;
}

function renderNewServerEditor() {
  const onSave = renderAddDialog();
  // The created server is the last staged entry; the picker's toggles come first.
  const onAdd = vi.fn();
  onSave.mockImplementation((next: ServerInput[]) => onAdd(next.at(-1)));
  fireEvent.click(screen.getByRole("button", { name: "Add a new server" }));
  fireEvent.click(screen.getByTestId("settings-mcp-servers-editor-transport-remote"));
  fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-name-input"), {
    target: { value: "docs" },
  });
  fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-url-input"), {
    target: { value: "https://example.com/mcp" },
  });
  return onAdd;
}

function serveConfiguredServers() {
  server.use(
    http.get("*/api/settings/mcp-servers", () =>
      HttpResponse.json({ mcp_servers: mcpManagementServerFixtures })
    )
  );
}

// The picker owns which configured servers an agent gets: checked state is the
// saved agent plus staging, and Save hands back the full next staged list.
describe("Agent MCP server picker", () => {
  it("Should check saved and staged servers and stage only the person's changes", async () => {
    serveConfiguredServers();
    const onSave = renderAddDialog({
      agent: { ...agentWithMcp, mcp_servers: [{ name: "sentry", reference: true }] },
      additions: [
        { name: "linear", reference: true },
        { name: "local-docs", command: "docs-server" },
      ],
    });
    const sentry = await screen.findByRole("checkbox", { name: "sentry" });
    expect(sentry).toBeChecked();
    expect(sentry).toHaveAttribute("aria-disabled", "true");
    // A screen reader hears why the saved server can't be unchecked.
    expect(sentry).toHaveAccessibleDescription("Already added");
    expect(screen.getByRole("checkbox", { name: "linear" })).not.toHaveAccessibleDescription();
    expect(screen.getByRole("checkbox", { name: "linear" })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "notion" })).not.toBeChecked();
    expect(screen.getByTestId("agent-mcp-picker-save")).toHaveTextContent("Save · 2 servers");

    fireEvent.click(screen.getByRole("checkbox", { name: "linear" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "notion" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "grafana" }));
    expect(screen.getByTestId("agent-mcp-picker-save")).toHaveTextContent("Save · 3 servers");
    fireEvent.click(screen.getByTestId("agent-mcp-picker-save"));

    expect(onSave).toHaveBeenCalledWith([
      { name: "local-docs", command: "docs-server" },
      { name: "notion", reference: true },
      { name: "grafana", reference: true },
    ]);
  });

  it("Should stage removal of a saved server with a new attachment", async () => {
    serveConfiguredServers();
    const onSave = renderAddDialog({
      agent: {
        ...agentWithMcp,
        can_remove_mcp_servers: true,
        mcp_servers: [{ name: "sentry", reference: true }],
      },
    });
    const saved = await screen.findByRole("checkbox", { name: "sentry" });
    fireEvent.click(saved);
    expect(saved).not.toBeChecked();
    fireEvent.click(screen.getByRole("checkbox", { name: "linear" }));
    expect(onSave).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("agent-mcp-picker-save"));
    expect(onSave).toHaveBeenCalledWith([{ name: "linear", reference: true }], ["sentry"]);
  });

  it("Should leave a server named like an inherited property unchecked until it is toggled", async () => {
    const notion = mcpManagementServerFixtures.find(entry => entry.name === "notion")!;
    server.use(
      http.get("*/api/settings/mcp-servers", () =>
        HttpResponse.json({ mcp_servers: [{ ...notion, name: "constructor" }] })
      )
    );
    const onSave = renderAddDialog();
    const inherited = await screen.findByRole("checkbox", { name: "constructor" });
    expect(inherited).not.toBeChecked();

    fireEvent.click(inherited);
    expect(inherited).toBeChecked();
    fireEvent.click(screen.getByTestId("agent-mcp-picker-save"));
    expect(onSave).toHaveBeenCalledWith([{ name: "constructor", reference: true }]);
  });

  it("Should free an unchecked staged name for a new server and leave it out of Save", async () => {
    serveConfiguredServers();
    const onSave = renderAddDialog({ additions: [{ name: "linear", reference: true }] });
    fireEvent.click(await screen.findByRole("checkbox", { name: "linear" }));
    expect(screen.getByTestId("agent-mcp-picker-save")).toHaveTextContent(/^Save$/);

    fireEvent.click(screen.getByRole("button", { name: "Add a new server" }));
    fireEvent.click(screen.getByTestId("settings-mcp-servers-editor-transport-stdio"));
    fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-name-input"), {
      target: { value: "linear" },
    });
    fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-command-input"), {
      target: { value: "linear-server" },
    });
    expect(screen.queryByText("This agent already has this server.")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(onSave).toHaveBeenCalledWith([
      expect.objectContaining({ name: "linear", command: "linear-server" }),
    ]);
  });

  it("Should describe each server from its source, sign-in state and tool count", async () => {
    serveConfiguredServers();
    renderAddDialog();
    const list = await screen.findByTestId("agent-mcp-picker-list");
    const row = (name: string) =>
      within(list).getByRole("checkbox", { name }).closest("label") as HTMLElement;
    expect(row("linear")).toHaveTextContent("Remote · Added by a file in this project");
    expect(row("linear")).toHaveTextContent("Needs sign-in");
    expect(row("github-local")).toHaveTextContent("Runs on this computer");
    expect(row("sentry")).toHaveTextContent("18 tools");
    expect(row("sentry")).not.toHaveTextContent("Needs sign-in");
  });

  it("Should filter by name and say plainly when nothing matches or nothing exists", async () => {
    serveConfiguredServers();
    renderAddDialog();
    const search = await screen.findByRole("textbox", { name: "Search servers" });
    fireEvent.change(search, { target: { value: "SENT" } });
    expect(
      within(screen.getByTestId("agent-mcp-picker-list")).getAllByRole("checkbox")
    ).toHaveLength(1);
    fireEvent.change(search, { target: { value: "zzz" } });
    expect(screen.getByText("No servers match “zzz”.")).toBeInTheDocument();
  });

  it("Should keep picked servers when a new server is created from the picker", async () => {
    serveConfiguredServers();
    const onSave = renderAddDialog();
    fireEvent.click(await screen.findByRole("checkbox", { name: "notion" }));
    fireEvent.click(screen.getByRole("button", { name: "Add a new server" }));
    fireEvent.click(screen.getByTestId("settings-mcp-servers-editor-transport-stdio"));
    fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-name-input"), {
      target: { value: "docs" },
    });
    fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-command-input"), {
      target: { value: "docs-server" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(onSave).toHaveBeenCalledWith([
      { name: "notion", reference: true },
      expect.objectContaining({ name: "docs", command: "docs-server" }),
    ]);
  });

  it("Should offer adding a server when the person has none yet", async () => {
    renderAddDialog();
    expect(await screen.findByText(/You have no servers to pick yet/)).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Search servers" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add a new server" })).toBeEnabled();
  });
});

describe("Agent MCP attachment credentials", () => {
  it("Should ignore hidden HTTP header rows when switching to stdio", () => {
    const onAdd = renderNewServerEditor();
    fireEvent.click(screen.getByRole("button", { name: "Add header credential" }));
    expect(screen.getByRole("button", { name: "Add server" })).toBeDisabled();
    fireEvent.click(screen.getByTestId("settings-mcp-servers-editor-transport-stdio"));
    fireEvent.change(screen.getByTestId("settings-mcp-servers-editor-command-input"), {
      target: { value: "docs-server" },
    });
    expect(screen.getByRole("button", { name: "Add server" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(onAdd).toHaveBeenCalledWith(expect.objectContaining({ command: "docs-server" }));
    expect(onAdd.mock.calls[0][0]).not.toHaveProperty("secret_header_values");
  });

  it("Should reject header names that repeat after trimming and case folding", () => {
    const onAdd = renderNewServerEditor();
    fireEvent.click(screen.getByRole("button", { name: "Add header credential" }));
    fireEvent.change(screen.getByLabelText("Header secret 1"), { target: { value: "first" } });
    fireEvent.click(screen.getByRole("button", { name: "Add header credential" }));
    fireEvent.change(screen.getByLabelText("Header name 2"), {
      target: { value: " authorization " },
    });
    fireEvent.change(screen.getByLabelText("Header secret 2"), { target: { value: "second" } });
    expect(screen.getByRole("alert")).toHaveTextContent("Header names must be unique");
    expect(screen.getByRole("button", { name: "Add server" })).toBeDisabled();
    expect(onAdd).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Remove header 2" }));
    expect(screen.getByLabelText("Header secret 1")).toHaveValue("first");
    expect(screen.queryByLabelText("Header secret 2")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(onAdd).toHaveBeenCalledWith(
      expect.objectContaining({ secret_header_values: { Authorization: "first" } })
    );
  });
  it("Should reject invalid header names before staging and recover after correction", () => {
    const onAdd = renderNewServerEditor();
    fireEvent.click(screen.getByRole("button", { name: "Add header credential" }));
    fireEvent.change(screen.getByLabelText("Header name 1"), {
      target: { value: "Authorization:" },
    });
    fireEvent.change(screen.getByLabelText("Header secret 1"), { target: { value: "credential" } });
    expect(screen.getByRole("alert")).toHaveTextContent("valid HTTP header name");
    expect(screen.getByRole("button", { name: "Add server" })).toBeDisabled();
    expect(onAdd).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Header name 1"), {
      target: { value: "Authorization" },
    });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(onAdd).toHaveBeenCalledWith(
      expect.objectContaining({ secret_header_values: { Authorization: "credential" } })
    );
  });
  it.each(["Content-Type", "Cookie", "MCP-Session-Id", "proxy-authorization", "set-cookie"])(
    "Should reject reserved header %s before staging",
    name => {
      const onAdd = renderNewServerEditor();
      fireEvent.click(screen.getByRole("button", { name: "Add header credential" }));
      fireEvent.change(screen.getByLabelText("Header name 1"), { target: { value: name } });
      fireEvent.change(screen.getByLabelText("Header secret 1"), {
        target: { value: "credential" },
      });
      expect(screen.getByRole("alert")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Add server" })).toBeDisabled();
      expect(onAdd).not.toHaveBeenCalled();
    }
  );

  it("Should reject Authorization while OAuth is enabled and recover when it is disabled", () => {
    const onAdd = renderNewServerEditor();
    fireEvent.click(screen.getByRole("button", { name: "Add header credential" }));
    fireEvent.change(screen.getByLabelText("Header secret 1"), { target: { value: "credential" } });
    fireEvent.click(screen.getByTestId("settings-mcp-servers-editor-mode-advanced"));
    fireEvent.click(screen.getByRole("switch", { name: "Use OAuth" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Authorization is managed by OAuth");
    expect(screen.getByRole("button", { name: "Add server" })).toBeDisabled();
    expect(onAdd).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("switch", { name: "Use OAuth" }));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(onAdd).toHaveBeenCalledWith(
      expect.objectContaining({ secret_header_values: { Authorization: "credential" } })
    );
  });
});
