// Invariant: the editors save real files through the digest guard, and tell the truth when a
// file can't be shown or a route doesn't answer yet; Permissions offers the five levels, marks Auto
// unavailable from provider data, and saves exceptions and approval reach with the definition.
// Owner: the agent-editors components, over HTTP; canonical suite for UT-077, UT-078, UT-083,
// UT-058 (agent editor half), UT-096 and the check-in source rows and Add source dialog
// (UT-070 to UT-076).
// HTTP is the mocked boundary; the router blocker has no router here, so it is stubbed.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import type { ReactElement } from "react";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { createDeferred } from "@/test/event-recorder";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import {
  settingsAutomationSectionFixture,
  settingsGeneralSectionFixture,
  settingsProvidersCollectionFixture,
} from "@/systems/settings/mocks";
import { handlers as statusHandlers } from "@/systems/status/mocks";

import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

import { primaryAgentFixture } from "../../mocks/fixtures";
import { handlers, resetAgentMockState } from "../../mocks/handlers";
import { routineFixture, monthlyLimitFixture } from "../../mocks/check-in-control-fixtures";
import { agentInstanceFixture } from "../../mocks/instance-fixtures";
import { seedAgentInstanceMock } from "../../mocks/instance-handlers";
import { memoryChangeFixture } from "../../mocks/memory-change-fixtures";
import { seedAgentMemoryChangesMock, seedAgentMemoryMock } from "../../mocks/memory-handlers";
import {
  sourceDraftFrom,
  sourceFromDraft,
  sourceValuePair,
  validateSourceDraft,
  type SourceParamValue,
} from "../../lib/agent-check-in-source-draft";
import type {
  AgentHeartbeatPayload,
  AgentHeartbeatSourceCatalog,
  AgentPayload,
  AgentSoulPayload,
} from "../../types";
import { CheckInBudgetCard } from "../agent-editors/check-in-budget-card";
import { CheckInAdvancedPermissions } from "../agent-editors/check-in-changes";
import { ScheduleRequiredReadsList } from "../agent-editors/check-in-schedule-required-reads";
import { CheckInRoutine } from "../agent-editors/check-in-routine";
import { AgentCheckInsEditor } from "../agent-editors/agent-check-ins-editor";
import { AgentMemoryEditor } from "../agent-editors/agent-memory-editor";
import { AgentPermissionsEditor } from "../agent-editors/agent-permissions-editor";
import { AgentSettingsAccessSection } from "../agent-settings-access-section";
import { buildSettingsDraftFromAgent } from "../../lib/agent-settings-draft";
import {
  AgentWhatItDoesEditor,
  type AgentEditorProps,
} from "../agent-editors/agent-what-it-does-editor";

const navigateMock = vi.hoisted(() => vi.fn());

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useBlocker: () => ({ status: "idle", proceed: undefined, reset: undefined }),
  useNavigate: () => navigateMock,
}));

// The editors also read shell data: projects, tools, sessions, providers, models and Settings.
// Serve all of it and fail any unhandled request in-process. MSW would otherwise pass it to a
// real socket, and the refused connection fails the mocked requests queued on it (#1445).
const shellHandlers = [
  http.get("*/api/roles", () =>
    HttpResponse.json({ roles: [{ role: "action_review", enabled: true, diagnostics: [] }] })
  ),
  compozyApiMock.get("/api/workspaces", () => HttpResponse.json({ workspaces: [] })),
  compozyApiMock.get("/api/tools", () =>
    HttpResponse.json({ tools: [], count: 0, total: 0, has_more: false })
  ),
  compozyApiMock.get("/api/sessions", () =>
    HttpResponse.json({ sessions: [], page: { has_more: false, limit: 50, total: 0 } })
  ),
  compozyApiMock.get("/api/automation/triggers", () =>
    HttpResponse.json({ triggers: [], page: { has_more: false, limit: 50, total: 0 } })
  ),
  compozyApiMock.get("/api/automation/jobs", () =>
    HttpResponse.json({ jobs: [], page: { has_more: false, limit: 50, total: 0 } })
  ),
  compozyApiMock.get("/api/providers", () => HttpResponse.json({ providers: [] })),
  compozyApiMock.get("/api/settings/automation", () =>
    HttpResponse.json(settingsAutomationSectionFixture)
  ),
  compozyApiMock.get("/api/settings/general", () =>
    HttpResponse.json(settingsGeneralSectionFixture)
  ),
  compozyApiMock.get("/api/settings/providers", () =>
    HttpResponse.json({ ...settingsProvidersCollectionFixture, providers: [] })
  ),
  compozyApiMock.get("/api/model-catalog/models", () => HttpResponse.json({ models: [] })),
  compozyApiMock.get("/api/model-catalog/sources/status", () => HttpResponse.json({ sources: [] })),
];
const server = setupServer(...profileHandlers, ...statusHandlers, ...handlers, ...shellHandlers);
const agent: AgentPayload = { ...primaryAgentFixture, label: "Triage Lead" };

function props(overrides: Partial<AgentEditorProps> = {}): AgentEditorProps {
  return { agent, workspace: null, state: "idle", readOnly: false, ...overrides };
}

function renderEditor(editor: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{editor}</QueryClientProvider>);
}

function soulPayload(overrides: Partial<AgentSoulPayload>): AgentSoulPayload {
  return {
    active: true,
    present: true,
    enabled: true,
    valid: true,
    validation_status: "valid",
    digest: "soul-1",
    body: "Keep issues moving.",
    frontmatter: { tone: ["direct"], constraints: ["Delete files"] },
    limits: { max_body_bytes: 65536 },
    config_provenance: {
      digest: "cfg",
      enabled: true,
      context_projection_bytes: 0,
      max_body_bytes: 65536,
    },
    agent_name: agent.name,
    ...overrides,
  } as AgentSoulPayload;
}

function serveSoul(payload: AgentSoulPayload) {
  server.use(http.get("*/api/agents/:name/soul", () => HttpResponse.json(payload)));
}

function heartbeatPayload(overrides: Partial<AgentHeartbeatPayload> = {}): AgentHeartbeatPayload {
  return {
    active: true,
    present: true,
    enabled: true,
    valid: true,
    validation_status: "valid",
    digest: "beat-1",
    schema_version: 1,
    agent_name: agent.name,
    guidance_markdown: "",
    frontmatter: {
      version: 1,
      enabled: true,
      preferences: {
        min_interval: "30m",
        active_hours: [{ timezone: "UTC", start: "09:00", end: "18:00" }],
      },
      context: { include: ["session_health"] },
    },
    limits: { max_body_bytes: 65536 },
    preferences: { min_interval: "30m", context: {} },
    prompt: {
      active: true,
      context: {},
      max_body_bytes: 65536,
      max_bytes: 65536,
      preferences: { context: {}, min_interval: "30m" },
      truncated: false,
    },
    config_provenance: {
      digest: "cfg",
      subset: {
        active_session_only: false,
        allow_active_hours_preferences: true,
        context_projection_bytes: 0,
        default_interval: "30m",
        enabled: true,
        max_body_bytes: 65536,
        max_wakes_per_cycle: 1,
        min_interval: "15m",
        session_health_hook_min_interval: "1m",
        session_health_stale_after: "10m",
        wake_cooldown: "1m",
        wake_event_retention: "24h",
      },
    },
    ...overrides,
  } as AgentHeartbeatPayload;
}

function serveHeartbeat(payload: AgentHeartbeatPayload) {
  server.use(http.get("*/api/agents/:name/heartbeat", () => HttpResponse.json(payload)));
}

const MEMORY = `- 2026-10-31 · compozy · Dispatch one executor per issue.
- 2020-01-02 · reloaddev · The old staging host. · until 2020-02-01
Prefer short status updates.
`;

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
beforeEach(() => {
  resetAgentMockState();
  navigateMock.mockReset();
});
afterEach(() => {
  cleanup();
  server.resetHandlers();
});
afterAll(() => server.close());

describe("Instructions", () => {
  it("Should show the blank page with examples when there's no file", async () => {
    serveSoul(soulPayload({ present: false, body: "", frontmatter: {} }));
    renderEditor(<AgentWhatItDoesEditor {...props()} />);
    expect(await screen.findByText("Start from an example")).toBeTruthy();
    expect(screen.getByRole("heading", { level: 2, name: "Instructions" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Keep issues moving" })).toBeTruthy();
  });

  it("Should add a limit in the interface language and hide one saved in another", async () => {
    serveSoul(soulPayload({}));
    const user = userEvent.setup();
    const previous = getLocalePreference();
    setLocalePreference("pt-BR");
    try {
      renderEditor(<AgentWhatItDoesEditor {...props()} />);
      expect(await screen.findByRole("button", { name: "Remover Delete files" })).toBeVisible();
      expect(screen.queryByRole("button", { name: "Excluir arquivos" })).toBeNull();

      await user.click(screen.getByRole("button", { name: "Gastar dinheiro" }));
      expect(screen.getByRole("button", { name: "Remover Gastar dinheiro" })).toBeVisible();
      expect(screen.queryByRole("button", { name: "Gastar dinheiro" })).toBeNull();
    } finally {
      cleanup();
      setLocalePreference(previous);
    }
  });

  it("Should offer Use theirs and Keep mine on a conflict, and keep mine on the new digest", async () => {
    serveSoul(soulPayload({}));
    const puts: { expected_digest: string; body: string }[] = [];
    server.use(
      http.put("*/api/agents/:name/soul", async ({ request }) => {
        const body = (await request.json()) as { expected_digest: string; body: string };
        puts.push(body);
        if (body.expected_digest === "soul-1") {
          serveSoul(
            soulPayload({ digest: "soul-2", body: "Keep issues moving.\n\nFlag old reviews." })
          );
          return HttpResponse.json({ error: "conflict" }, { status: 409 });
        }
        return HttpResponse.json({ soul: soulPayload({ digest: "soul-3", body: body.body }) });
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentWhatItDoesEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Friendly" }));
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("Triage Lead changed this while you were editing")).toBeTruthy();
    expect(screen.getByText('Adds "Flag old reviews."')).toBeTruthy();
    expect(screen.getByRole("button", { name: "Use theirs" })).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Keep mine" }));
    await waitFor(() => expect(puts).toHaveLength(2));
    expect(puts[1]?.expected_digest).toBe("soul-2");
    expect(puts[1]?.body).toContain('- "friendly"');
    await waitFor(() =>
      expect(screen.queryByText("Triage Lead changed this while you were editing")).toBeNull()
    );
  });

  it("Should adopt their version on Use theirs", async () => {
    serveSoul(soulPayload({}));
    server.use(
      http.put("*/api/agents/:name/soul", () => {
        serveSoul(soulPayload({ digest: "soul-2", frontmatter: { tone: ["formal"] } }));
        return HttpResponse.json({ error: "conflict" }, { status: 409 });
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentWhatItDoesEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Friendly" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await user.click(await screen.findByRole("button", { name: "Use theirs" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Formal" }).getAttribute("aria-pressed")).toBe(
        "true"
      )
    );
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
  });

  it("Should open a file with a table in Advanced only, with the reason", async () => {
    serveSoul(soulPayload({ body: "| Step | Who |\n| --- | --- |\n| Tag | Ana |" }));
    renderEditor(<AgentWhatItDoesEditor {...props()} />);
    expect(
      await screen.findByText(
        "This file has a table the editor can't show, so it opens here. Nothing gets lost."
      )
    ).toBeTruthy();
    expect(screen.queryByRole("textbox", { name: "Instructions" })).toBeNull();
    expect(screen.queryByText("How it should sound")).toBeNull();
    expect(
      (screen.getByRole("textbox", { name: "The file behind this page" }) as HTMLTextAreaElement)
        .value
    ).toContain("| Step | Who |");
  });

  it("Should show validation errors and not save invalid raw content", async () => {
    serveSoul(soulPayload({ body: "| a | b |\n| --- | --- |" }));
    const put = vi.fn();
    server.use(
      http.post("*/api/agents/:name/soul/validate", () =>
        HttpResponse.json(
          soulPayload({
            valid: false,
            validation_status: "invalid",
            diagnostics: [
              {
                code: "malformed_frontmatter",
                message: "SOUL.md frontmatter is not valid YAML",
                severity: "error",
                line: 2,
              },
            ],
          })
        )
      ),
      http.put("*/api/agents/:name/soul", () => {
        put();
        return HttpResponse.json({});
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentWhatItDoesEditor {...props()} />);
    const file = await screen.findByRole("textbox", { name: "The file behind this page" });
    fireEvent.change(file, { target: { value: "---\ntone: [direct\n---\n" } });
    await user.click(await screen.findByRole("button", { name: "Save" }));
    expect(await screen.findByText("Line 2: This file is not valid YAML")).toBeTruthy();
    expect(screen.getByText("Fix the file first")).toBeTruthy();
    expect(put).not.toHaveBeenCalled();
  });

  it("Should be read-only and name the owner when an extension owns the agent", async () => {
    serveSoul(soulPayload({}));
    renderEditor(
      <AgentWhatItDoesEditor
        {...props({ agent: { ...agent, package_owned: true }, readOnly: true })}
      />
    );
    expect(
      await screen.findByText(
        "An extension owns this agent, so you can read this page but not change it. Duplicate the agent to make changes."
      )
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Remove Delete files" })).toBeNull();
    expect(screen.queryByRole("textbox", { name: "Add something it must never do" })).toBeNull();
  });
});

describe("Heartbeat", () => {
  it("Should show that checks need a place when the agent runs nowhere", async () => {
    serveHeartbeat(heartbeatPayload());
    const onAddToProject = vi.fn();
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props({ onAddToProject })} />);
    expect(await screen.findByText("Nowhere to check in yet")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Add it to a project" }));
    expect(onAddToProject).toHaveBeenCalled();
  });

  it.each([null, "@user"])(
    "Should enable its project checks from definition scope %s",
    async workspace => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({
          agent_name: agent.name,
          checks_enabled: false,
          last_wake_at: "",
          next_wake_at: "",
        }),
      ]);
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props({ workspace })} />);
      await user.click(await screen.findByRole("button", { name: "Turn on heartbeat" }));
      await waitFor(() =>
        expect(screen.getByRole("switch", { name: "Heartbeat" }).getAttribute("aria-checked")).toBe(
          "true"
        )
      );
    }
  );

  it("Should say the heartbeat is off once checks were turned off", async () => {
    serveHeartbeat(heartbeatPayload());
    seedAgentInstanceMock([
      agentInstanceFixture({
        agent_name: agent.name,
        checks_enabled: false,
        last_wake_at: new Date().toISOString(),
        next_wake_at: "",
      }),
    ]);
    renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findByText("Heartbeat is off")).toBeTruthy();
    expect(screen.queryByText("Next heartbeat")).toBeNull();
  });

  it("Should not claim a report for a real run that delivered nothing", async () => {
    serveHeartbeat(heartbeatPayload());
    seedAgentInstanceMock([agentInstanceFixture({ agent_name: agent.name })]);
    server.use(
      http.get("*/api/agent-instances/:id/occurrences/:occurrence", () =>
        HttpResponse.json({ state: "finished", result: "skipped", reason: "duplicate_suppressed" })
      )
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    await user.click(await screen.findByRole("button", { name: "Try it now" }));
    await user.click(await screen.findByRole("button", { name: "Run it for real" }));

    expect(await screen.findByText("It already told you this recently.")).toBeTruthy();
    expect(screen.queryByText("Done. It told you in its main chat.")).toBeNull();
  });

  it("Should turn checks on without writing a file the operator never chose", async () => {
    serveHeartbeat(heartbeatPayload({ present: false }));
    const puts: unknown[] = [];
    server.use(
      http.put("*/api/agents/:name/heartbeat", async ({ request }) => {
        puts.push(await request.json());
        return HttpResponse.json({});
      })
    );
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, checks_enabled: false, last_wake_at: "" }),
    ]);
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Turn on heartbeat" }));
    await waitFor(() =>
      expect(screen.getByRole("switch", { name: "Heartbeat" }).getAttribute("aria-checked")).toBe(
        "true"
      )
    );
    expect(puts).toEqual([]);
  });

  it("Should map reasons from real heartbeats and a dry run's digest", async () => {
    serveHeartbeat(heartbeatPayload());
    const now = new Date();
    seedAgentInstanceMock(
      [agentInstanceFixture({ agent_name: agent.name, last_wake_at: now.toISOString() })],
      [
        {
          id: "c1",
          occurrence_id: "occ-1",
          proposals: { auto_accepted: 0, waiting: 0 },
          result: "failed",
          reason: "triage_timeout",
          created_at: now.toISOString(),
          tool_calls: [],
          tools_status: "enabled",
          read_evidence: [],
          unsatisfied_reads: [],
          sources: [],
          quiet_reason: "",
          evidence: "recorded",
          called_model: true,
        },
      ],
      [{ key: "session:1", summary: "Migrate tokens session is stuck" }]
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findByText("It ran out of time.")).toBeTruthy();
    expect(screen.getByRole("heading", { level: 2, name: "Heartbeat" })).toBeTruthy();
    expect(screen.getByText("Next heartbeat")).toBeTruthy();
    expect(screen.getByRole("list", { name: "Recent heartbeats" })).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Try it now" }));
    expect(await screen.findByText("It would look into 1 thing")).toBeTruthy();
    expect(screen.getByText("Migrate tokens session is stuck")).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Run it for real" }));
    expect(await screen.findByText("Done. It told you in its main chat.")).toBeTruthy();
  });

  it.each([
    [
      "en",
      "About Heartbeat",
      "A heartbeat, also called a check-in, is one scheduled look that the agent takes by itself.",
    ],
    [
      "pt-BR",
      "Sobre o Heartbeat",
      "Um heartbeat, também chamado de check-in, é uma verificação agendada que o agente faz por conta própria.",
    ],
  ] as const)(
    "Should explain a heartbeat and a check-in beside the page title in %s",
    async (locale, label, meaning) => {
      serveHeartbeat(heartbeatPayload());
      const user = userEvent.setup();
      const previous = getLocalePreference();
      setLocalePreference(locale);
      try {
        renderEditor(<AgentCheckInsEditor {...props()} />);
        await user.click(await screen.findByRole("button", { name: label }));
        expect((await screen.findAllByText(meaning)).length).toBeGreaterThan(0);
      } finally {
        cleanup();
        setLocalePreference(previous);
      }
    }
  );

  it("Should group today's quiet heartbeats as the daemon counts them", async () => {
    serveHeartbeat(heartbeatPayload());
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
    ]);
    const at = new Date().toISOString();
    server.use(
      http.get("*/api/agent-instances/quiet-check-ins", () =>
        HttpResponse.json({
          agents: [],
          groups: [
            {
              id: "grp-1",
              agent_instance_id: "inst-1",
              agent_name: agent.name,
              reason: "nothing_found",
              evidence: "recorded",
              count: 4,
              first_at: at,
              last_at: at,
              sources: [],
            },
          ],
          source_failures: [],
          history_from: "2026-01-01T00:00:00Z",
          recorded_total: 4,
          called_model_total: 0,
          unknown_total: 0,
        })
      )
    );
    renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findByRole("button", { name: /Nothing found.*4 heartbeats/ })).toBeTruthy();
  });

  it("Should say so plainly when the routes don't answer yet", async () => {
    serveHeartbeat(heartbeatPayload());
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
    ]);
    server.use(
      http.get("*/api/agent-instances/:id/check-ins", () =>
        HttpResponse.json({ code: "not_implemented" }, { status: 501 })
      ),
      http.post("*/api/agent-instances/:id/check", () =>
        HttpResponse.json({ code: "not_found" }, { status: 404 })
      )
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findByText("Heartbeats will show up here once they start.")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Try it now" }));
    expect(await screen.findByText("This can't run here yet.")).toBeTruthy();
  });

  it("Should offer Use theirs and Keep mine on a conflict", async () => {
    serveHeartbeat(heartbeatPayload());
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
    ]);
    server.use(
      http.put("*/api/agents/:name/heartbeat", () =>
        HttpResponse.json({ error: "conflict" }, { status: 409 })
      )
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("switch", { name: "Sessions having trouble" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("button", { name: "Keep mine" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Use theirs" })).toBeTruthy();
  });

  const SOURCES = [
    {
      id: "new-issues",
      kind: "forge-github/issues",
      with: { repo: "compozy/compozy", exclude_labels: ["wontfix", "duplicate"], backfill: "0s" },
    },
    { id: "deploys", script: "failed-deploys", with: { env: "production", retry: { max: 3 } } },
  ];

  function sourcesPayload(sources: readonly object[] = SOURCES, digest = "beat-1") {
    const base = heartbeatPayload();
    return heartbeatPayload({
      digest,
      frontmatter: {
        ...base.frontmatter,
        context: { include: ["session_health"], sources },
      } as AgentHeartbeatPayload["frontmatter"],
    });
  }

  function serveSourceCatalog(overrides: Record<string, unknown> = {}) {
    server.use(
      http.get("*/api/agents/:name/heartbeat/sources", () =>
        HttpResponse.json({
          agent: agent.name,
          scripts_enabled: true,
          limits: { max_per_agent: 16, max_items: 20 },
          kinds: [
            { kind: "forge-github/issues", extension: "forge-github", title: "New GitHub issues" },
          ],
          scripts: [],
          ...overrides,
        })
      )
    );
  }

  it("Should open a file with sources in the form and keep them through a save [UT-070]", async () => {
    serveHeartbeat(sourcesPayload());
    serveSourceCatalog();
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
    ]);
    const bodies: string[] = [];
    server.use(
      http.put("*/api/agents/:name/heartbeat", async ({ request }) => {
        const { body } = (await request.json()) as { body: string };
        bodies.push(body);
        return HttpResponse.json({ heartbeat: sourcesPayload(SOURCES, "beat-2") });
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    expect(await screen.findByText("How often")).toBeTruthy();
    expect(screen.queryByText(/has settings the editor can't show/)).toBeNull();
    expect(await screen.findByText("New GitHub issues")).toBeTruthy();
    expect(screen.getByText("failed-deploys")).toBeTruthy();

    await user.click(screen.getByRole("switch", { name: "Sessions having trouble" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toContain(
      [
        "context:",
        "  include: []",
        "  sources:",
        '    - id: "new-issues"',
        '      kind: "forge-github/issues"',
        "      with:",
        '        repo: "compozy/compozy"',
        '        exclude_labels: ["wontfix","duplicate"]',
        '        backfill: "0s"',
        '    - id: "deploys"',
        '      script: "failed-deploys"',
        "      with:",
        '        env: "production"',
        '        retry: {"max":3}',
      ].join("\n")
    );
  });

  it("Should say how each source last went, never OK before its first read [UT-071]", async () => {
    const minutesAgo = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
    const declared = [
      { id: "fresh", kind: "forge-github/issues" },
      { id: "issues", kind: "forge-github/issues", with: { repo: "compozy/compozy" } },
      { id: "broken", kind: "forge-github/issues" },
      { id: "deploys", script: "failed-deploys" },
      { id: "off", kind: "forge-github/pulls" },
    ];
    serveHeartbeat(sourcesPayload(declared));
    serveSourceCatalog();
    const status = { failure_streak: 0, last_item_count: 0 };
    seedAgentInstanceMock([
      agentInstanceFixture({
        agent_name: agent.name,
        last_wake_at: new Date().toISOString(),
        sources: [
          { ...status, id: "fresh", status: "pending_first_poll" },
          {
            ...status,
            id: "issues",
            status: "ok",
            last_item_count: 1,
            last_polled_at: minutesAgo(2.5),
            last_success_at: minutesAgo(2.5),
          },
          {
            ...status,
            id: "broken",
            status: "failing",
            failure_streak: 3,
            error: { code: "source_credential_expired", detail: "GitHub sign-in expired" },
          },
          {
            ...status,
            id: "deploys",
            status: "disabled",
            error: { code: "source_scripts_disabled", detail: "" },
          },
          {
            ...status,
            id: "off",
            status: "unavailable",
            error: { code: "source_kind_unavailable", detail: "" },
          },
        ],
      }),
    ]);
    renderEditor(<AgentCheckInsEditor {...props()} />);

    // The file's sources render before the instance read lands; the outcomes come from that read.
    await waitFor(() =>
      expect(screen.getAllByTestId("check-in-source-row").map(row => row.textContent)).toEqual([
        expect.stringContaining("Not checked yet"),
        expect.stringContaining("Checked 2 min ago · 1 new"),
        expect.stringContaining("Couldn't check: GitHub sign-in expired"),
        expect.stringContaining("Scripts are turned off"),
        expect.stringContaining("Extension forge-github is off"),
      ])
    );
    const rows = screen.getAllByTestId("check-in-source-row");
    expect(rows[1]).toHaveTextContent("compozy/compozy");
    expect(rows[0]).not.toHaveTextContent("Checked");
  });

  it("Should list each source's outcome above what it found, and say a check is running [UT-075]", async () => {
    serveHeartbeat(sourcesPayload());
    serveSourceCatalog();
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
    ]);
    server.use(
      http.post("*/api/agent-instances/:id/check", async ({ request }) => {
        const { dry_run } = (await request.json()) as { dry_run: boolean };
        if (!dry_run) return HttpResponse.json({ gate: "source_poll_in_flight" });
        return HttpResponse.json({
          gate: "would_run",
          digest: [{ key: "source:new-issues:compozy/compozy#1201", summary: "#1201 No owner" }],
          sources: [
            { id: "new-issues", result: "ok", items: 1, more: false, duration_ms: 412 },
            {
              id: "deploys",
              result: "failing",
              items: 0,
              more: false,
              duration_ms: 9,
              error: { code: "source_script_failed", detail: "exit status 2" },
            },
          ],
        });
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Try it now" }));

    const outcomes = await screen.findByRole("list", { name: "Sources" });
    expect(outcomes.textContent).toContain("1 new");
    expect(outcomes.textContent).toContain("Couldn't check: exit status 2");
    const item = screen.getByText("#1201 No owner");
    expect(outcomes.compareDocumentPosition(item) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Run it for real" }));
    expect(await screen.findByText("A check is already running.")).toBeTruthy();
  });

  it("Should still say how each source went when a try finds nothing new", async () => {
    serveHeartbeat(sourcesPayload());
    serveSourceCatalog();
    seedCheckingInstance();
    server.use(
      http.post("*/api/agent-instances/:id/check", () =>
        HttpResponse.json({
          gate: "digest_empty",
          sources: [
            {
              id: "deploys",
              result: "failing",
              items: 0,
              more: false,
              duration_ms: 9,
              error: { code: "source_script_failed", detail: "exit status 2" },
            },
          ],
        })
      )
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Try it now" }));

    expect(await screen.findByText("Nothing new, so it didn't bother you.")).toBeTruthy();
    const outcomes = screen.getByRole("list", { name: "Sources" });
    expect(outcomes.textContent).toContain("Couldn't check: exit status 2");
    expect(screen.queryByRole("button", { name: "Run it for real" })).toBeNull();
  });

  const ISSUES_KIND = {
    kind: "forge-github/issues",
    extension: "forge-github",
    title: "New GitHub issues",
    params_schema: {
      type: "object",
      properties: {
        repo: { type: "string" },
        labels: { type: "array", items: { type: "string" } },
        backfill: { type: "string", format: "duration" },
      },
    },
  };
  const SCRIPT_SHA = "sha256:7f3a91c0d2b4e6f8a1c3e5b7d9f1a3c5e7b9d1f3a5c7e9b1d3f5a7c9e1b3d5e2";

  /**
   * Records each save and, as the daemon would, answers it and every later read with the sources
   * that save kept; reads before the first save fall through to the served file.
   */
  function captureHeartbeatWrites() {
    const bodies: string[] = [];
    let written: AgentHeartbeatPayload | undefined;
    server.use(
      http.get("*/api/agents/:name/heartbeat", () =>
        written ? HttpResponse.json(written) : undefined
      ),
      http.put("*/api/agents/:name/heartbeat", async ({ request }) => {
        const { body } = (await request.json()) as { body: string };
        bodies.push(body);
        const kept = SOURCES.filter(source => body.includes(`- id: "${source.id}"`));
        written = sourcesPayload(kept, `beat-${bodies.length + 1}`);
        return HttpResponse.json({ heartbeat: written });
      })
    );
    return bodies;
  }

  function seedCheckingInstance() {
    seedAgentInstanceMock([
      agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
    ]);
  }

  async function pickReads(user: ReturnType<typeof userEvent.setup>, option: string) {
    await user.click(await screen.findByRole("combobox", { name: "Reads" }));
    await user.click(await screen.findByRole("option", { name: option }));
  }

  it("Should translate cadence stops without replacing the selected interval", async () => {
    serveHeartbeat(sourcesPayload([]));
    seedCheckingInstance();
    const previous = getLocalePreference();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    // Base UI hides the thumb until it can measure the track. jsdom has no layout.
    const slider = await screen.findByLabelText("How often", { selector: 'input[type="range"]' });
    expect(slider).toHaveRole("slider");
    expect(slider).toHaveValue("2"); // The fixture selects the 30-minute stop.
    expect(screen.getByText("4 hr")).toBeInTheDocument();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByLabelText("Frequência", { selector: 'input[type="range"]' })).toBe(slider);
      expect(slider).toHaveRole("slider");
      expect(slider).toHaveValue("2");
      expect(screen.getByText("4 h")).toBeInTheDocument();
      expect(screen.queryByText("4 hr")).toBeNull();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should keep a source draft and third-party titles when the GitHub labels change language", async () => {
    serveHeartbeat(sourcesPayload([]));
    serveSourceCatalog({
      kinds: [ISSUES_KIND, { extension: "vendor", kind: "vendor/issues", title: "Vendor issues" }],
    });
    seedCheckingInstance();
    const user = userEvent.setup();
    const previous = getLocalePreference();
    renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Add source" }));
    const dialog = within(await screen.findByRole("dialog"));
    await pickReads(user, "New GitHub issues");
    const repo = dialog.getByLabelText("Repo");
    await user.type(repo, "compozy/compozy");

    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(await dialog.findByLabelText("Repositório")).toBe(repo);
      expect(repo).toHaveValue("compozy/compozy");
      const select = dialog.getByRole("combobox", { name: "Lê" });
      expect(select).toHaveTextContent("Novas issues do GitHub");
      await user.click(select);
      expect(await screen.findByRole("option", { name: "Vendor issues" })).toBeVisible();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should add a kind with its string, list and duration settings, checked before saving [UT-072]", async () => {
    serveHeartbeat(sourcesPayload([]));
    serveSourceCatalog({ kinds: [ISSUES_KIND] });
    seedCheckingInstance();
    const bodies = captureHeartbeatWrites();
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    await user.click(await screen.findByRole("button", { name: "Add source" }));
    const dialog = await screen.findByRole("dialog");
    await pickReads(user, "New GitHub issues");
    expect(within(dialog).getByLabelText("Name")).toHaveValue("issues");
    await user.type(within(dialog).getByLabelText("Repo"), "compozy/compozy");
    await user.type(within(dialog).getByLabelText("Labels"), "bug{Enter}needs-triage{Enter}");
    await user.type(within(dialog).getByLabelText("Backfill"), "soon");
    await user.clear(within(dialog).getByLabelText("Name"));
    await user.type(within(dialog).getByLabelText("Name"), "New Issues");
    await user.click(within(dialog).getByRole("button", { name: "Add source" }));

    expect(within(dialog).getByText("Use a length of time, like 30m or 24h.")).toBeTruthy();
    expect(
      within(dialog).getByText("Use lowercase letters, numbers and dashes, starting with a letter.")
    ).toBeTruthy();
    expect(bodies).toHaveLength(0);

    await user.clear(within(dialog).getByLabelText("Backfill"));
    await user.type(within(dialog).getByLabelText("Backfill"), "24h");
    await user.clear(within(dialog).getByLabelText("Name"));
    await user.type(within(dialog).getByLabelText("Name"), "new-issues");
    await user.click(within(dialog).getByRole("button", { name: "Add source" }));

    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toContain(
      [
        "  sources:",
        '    - id: "new-issues"',
        '      kind: "forge-github/issues"',
        "      with:",
        '        repo: "compozy/compozy"',
        '        labels: ["bug","needs-triage"]',
        '        backfill: "24h"',
      ].join("\n")
    );
  });

  it("Should hide Add at the catalog's limit, and offer it below the limit [UT-074]", async () => {
    const declared = (count: number) =>
      Array.from({ length: count }, (_, index) => ({
        id: `source-${index + 1}`,
        kind: "forge-github/issues",
      }));
    serveHeartbeat(sourcesPayload(declared(3)));
    serveSourceCatalog({ limits: { max_per_agent: 3, max_items: 20 } });
    seedCheckingInstance();
    const first = renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findAllByTestId("check-in-source-row")).toHaveLength(3);
    await waitFor(() => expect(screen.queryByRole("button", { name: "Add source" })).toBeNull());
    first.unmount();

    serveHeartbeat(sourcesPayload(declared(9)));
    serveSourceCatalog({ limits: { max_per_agent: 16, max_items: 20 } });
    renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findAllByTestId("check-in-source-row")).toHaveLength(9);
    expect(await screen.findByRole("button", { name: "Add source" })).toBeTruthy();
  });

  it("Should add a script with text values it reads by name [UT-076]", async () => {
    serveHeartbeat(sourcesPayload([]));
    serveSourceCatalog({
      kinds: [],
      scripts: [
        {
          name: "failed-deploys",
          executable: true,
          sha256: SCRIPT_SHA,
          approved: false,
          approved_sha256: null,
        },
      ],
    });
    seedCheckingInstance();
    const bodies = captureHeartbeatWrites();
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    await user.click(await screen.findByRole("button", { name: "Add source" }));
    const dialog = await screen.findByRole("dialog");
    await pickReads(user, "failed-deploys");
    await user.click(within(dialog).getByRole("button", { name: "Add a value" }));
    await user.type(within(dialog).getByLabelText("Name 1"), "env");
    await user.type(within(dialog).getByLabelText("Value 1"), "production");
    await user.click(within(dialog).getByRole("button", { name: "Add source" }));

    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toContain(
      [
        '    - id: "failed-deploys"',
        '      script: "failed-deploys"',
        "      with:",
        '        env: "production"',
      ].join("\n")
    );
  });

  it("Should say why the dialog has nothing to offer, and hide scripts when they're off", async () => {
    serveHeartbeat(sourcesPayload([]));
    serveSourceCatalog({ kinds: [], scripts: [] });
    seedCheckingInstance();
    const user = userEvent.setup();
    const view = renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Add source" }));
    const empty = await screen.findByRole("dialog");
    expect(empty).toHaveTextContent(
      "No sources installed. Add a script to sources/ or install an extension."
    );
    expect(within(empty).getByRole("button", { name: "Add source" })).toBeDisabled();
    view.unmount();

    serveSourceCatalog({
      kinds: [ISSUES_KIND],
      scripts_enabled: false,
      scripts: [
        {
          name: "failed-deploys",
          executable: true,
          sha256: SCRIPT_SHA,
          approved: false,
          approved_sha256: null,
        },
      ],
    });
    renderEditor(<AgentCheckInsEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Add source" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(
      "Scripts are turned off in your settings, so none are listed."
    );
    await user.click(await screen.findByRole("combobox", { name: "Reads" }));
    expect(await screen.findByRole("option", { name: "New GitHub issues" })).toBeTruthy();
    expect(screen.queryByRole("option", { name: "failed-deploys" })).toBeNull();
  });

  it("Should edit a source keeping what the form can't show, and remove one until saved", async () => {
    serveHeartbeat(sourcesPayload());
    serveSourceCatalog({ kinds: [ISSUES_KIND] });
    seedCheckingInstance();
    const bodies = captureHeartbeatWrites();
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    await user.click(await screen.findByRole("button", { name: "More for failed-deploys" }));
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByLabelText("Value 1")).toHaveValue("production");
    expect(dialog).toHaveTextContent("Some of its settings can only be changed in the file.");
    await user.clear(within(dialog).getByLabelText("Value 1"));
    await user.type(within(dialog).getByLabelText("Value 1"), "staging");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toContain(
      [
        '      script: "failed-deploys"',
        "      with:",
        '        env: "staging"',
        '        retry: {"max":3}',
      ].join("\n")
    );

    await user.click(await screen.findByRole("button", { name: "More for New GitHub issues" }));
    await user.click(await screen.findByRole("menuitem", { name: "Remove" }));
    await waitFor(() => expect(screen.getAllByTestId("check-in-source-row")).toHaveLength(1));
    expect(bodies).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(bodies).toHaveLength(2));
    expect(bodies[1]).not.toContain("new-issues");
    // Once the save settles, the editor shows the file the daemon answered with.
    await waitFor(() => expect(screen.queryByRole("button", { name: "Save" })).toBeNull());
    expect(screen.getAllByTestId("check-in-source-row")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "More for New GitHub issues" })).toBeNull();
  });

  it("Should keep an existing source editable when nothing is offered to add", async () => {
    serveHeartbeat(sourcesPayload());
    serveSourceCatalog({ kinds: [], scripts: [] });
    seedCheckingInstance();
    const bodies = captureHeartbeatWrites();
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    await user.click(await screen.findByRole("button", { name: "More for failed-deploys" }));
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).not.toHaveTextContent("No sources installed.");
    expect(within(dialog).getByLabelText("Name")).toHaveValue("deploys");
    await user.clear(within(dialog).getByLabelText("Value 1"));
    await user.type(within(dialog).getByLabelText("Value 1"), "staging");
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toContain(
      ['      script: "failed-deploys"', "      with:", '        env: "staging"'].join("\n")
    );
  });

  const WATCH_KIND = {
    kind: "x/watch",
    extension: "x",
    title: "Watch",
    params_schema: {
      type: "object",
      required: ["strict"],
      properties: {
        repo: { type: "string" },
        labels: { type: "array", items: { type: "string" } },
        since: { type: "string", format: "duration" },
        enabled: { type: "boolean", default: true },
        drafts: { type: "boolean", default: true },
        bots: { type: "boolean" },
        strict: { type: "boolean", default: false },
      },
    },
  };
  const WATCH_CATALOG = {
    kinds: [WATCH_KIND],
  } as unknown as AgentHeartbeatSourceCatalog;

  it.each([
    ["an explicit false over a true default", { enabled: false, strict: false }],
    ["an explicit true at its default", { enabled: true, strict: false }],
    [
      "empty text, an empty list and padded text",
      { repo: "", labels: [], since: " 24h ", strict: true },
    ],
    [
      "values outside the form",
      { strict: false, repo: 7, labels: "bug", limit: 20, nested: { a: [1, null] }, on: null },
    ],
  ])("Should save %s back exactly as the file wrote it", (_name, values) => {
    const source = { id: "watch", kind: "x/watch", with: values };
    const saved = sourceFromDraft(sourceDraftFrom(source, WATCH_CATALOG), WATCH_CATALOG);
    expect(saved).toEqual(source);
  });

  it("Should keep an empty with, and a script's values, exactly as written", () => {
    const empty = { id: "issues", kind: "forge-github/issues", with: {} };
    const script = { id: "deploys", script: "failed-deploys", with: { env: "", n: 2, ok: false } };
    for (const source of [empty, script]) {
      expect(sourceFromDraft(sourceDraftFrom(source, WATCH_CATALOG), WATCH_CATALOG)).toEqual(
        source
      );
    }
  });

  it("Should keep settings named like built-in object properties, and refuse a script value that would replace one", () => {
    const source = {
      id: "deploys",
      script: "failed-deploys",
      with: JSON.parse('{"env":"prod","constructor":{"a":1},"__proto__":{"b":2}}') as Record<
        string,
        unknown
      >,
    };
    const draft = sourceDraftFrom(source, WATCH_CATALOG);
    const saved = sourceFromDraft(draft, WATCH_CATALOG).with as Record<string, unknown>;
    expect(Object.entries(saved)).toEqual([
      ["env", "prod"],
      ["constructor", { a: 1 }],
      ["__proto__", { b: 2 }],
    ]);

    const clash = { ...draft, pairs: [...draft.pairs, sourceValuePair("constructor", "x")] };
    expect(validateSourceDraft(clash, WATCH_CATALOG, []).pairs).toBe("Each name can be used once.");
    expect(validateSourceDraft(draft, WATCH_CATALOG, []).pairs).toBeUndefined();
  });

  it("Should write only the settings the operator changed into a file that left them out", () => {
    const source = { id: "watch", kind: "x/watch", with: { repo: "a/b", strict: false } };
    const draft = sourceDraftFrom(source, WATCH_CATALOG);
    const save = (params: Record<string, SourceParamValue>) =>
      sourceFromDraft({ ...draft, params: { ...draft.params, ...params } }, WATCH_CATALOG).with;

    expect(save({})).toEqual({ repo: "a/b", strict: false });
    // A switch turned off over a true default, or toggled back to its default, is written.
    expect(save({ drafts: false, bots: false })).toEqual({
      repo: "a/b",
      strict: false,
      drafts: false,
      bots: false,
    });
    // Cleared text removes the key; new text is trimmed.
    expect(save({ repo: "  ", since: " 1h " })).toEqual({ strict: false, since: "1h" });
    // A required switch the file left out is written as it shows.
    const bare = sourceDraftFrom({ id: "watch", kind: "x/watch" }, WATCH_CATALOG);
    expect(sourceFromDraft(bare, WATCH_CATALOG).with).toEqual({ strict: false });
  });

  it("Should keep an explicit false through Edit and Save, and write a switch turned off", async () => {
    serveHeartbeat(
      sourcesPayload([{ id: "watch", kind: "x/watch", with: { repo: "a/b", enabled: false } }])
    );
    serveSourceCatalog({ kinds: [WATCH_KIND] });
    seedCheckingInstance();
    const bodies = captureHeartbeatWrites();
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    await user.click(await screen.findByRole("button", { name: "More for Watch" }));
    await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("switch", { name: "Enabled" })).not.toBeChecked();
    expect(within(dialog).getByRole("switch", { name: "Drafts" })).toBeChecked();
    await user.click(within(dialog).getByRole("switch", { name: "Drafts" }));
    await user.click(within(dialog).getByRole("button", { name: "Save" }));

    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toContain(
      [
        '      kind: "x/watch"',
        "      with:",
        '        repo: "a/b"',
        "        enabled: false",
        "        drafts: false",
        "        strict: false",
      ].join("\n")
    );
  });

  it("Should approve the hash it showed, and read the script again when it changed", async () => {
    serveHeartbeat(sourcesPayload([{ id: "deploys", script: "failed-deploys" }]));
    let catalogReads = 0;
    server.use(
      http.get("*/api/agents/:name/heartbeat/sources", () => {
        catalogReads += 1;
        return HttpResponse.json({
          agent: agent.name,
          scripts_enabled: true,
          limits: { max_per_agent: 16, max_items: 20 },
          kinds: [],
          scripts: [
            {
              name: "failed-deploys",
              executable: true,
              sha256: SCRIPT_SHA,
              approved: false,
              // Approved once, then edited: the notice asks for the new version.
              approved_sha256:
                "sha256:0000000000000000000000000000000000000000000000000000000000000000",
              line_count: 42,
            },
          ],
        });
      })
    );
    seedAgentInstanceMock([
      agentInstanceFixture({
        agent_name: agent.name,
        last_wake_at: new Date().toISOString(),
        sources: [{ id: "deploys", status: "unapproved", failure_streak: 0, last_item_count: 0 }],
      }),
    ]);
    const approvals: string[] = [];
    server.use(
      http.post("*/api/agents/:name/heartbeat/scripts/:script/approve", async ({ request }) => {
        approvals.push(((await request.json()) as { sha256: string }).sha256);
        return HttpResponse.json(
          { error: "script contents changed", code: "source_script_changed" },
          { status: 409 }
        );
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    const notice = await screen.findByTestId("check-in-script-approval");
    expect(notice).toHaveTextContent("Approve the new version of failed-deploys");
    expect(notice).toHaveTextContent("42 lines");
    expect(screen.getByTestId("check-in-source-row")).toHaveTextContent("Needs your approval");
    await user.click(within(notice).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(approvals).toEqual([SCRIPT_SHA]));
    await waitFor(() => expect(catalogReads).toBe(2));
  });

  it("Should ask for approval above Sources before the first check, even on a paused place", async () => {
    serveHeartbeat(
      sourcesPayload([
        { id: "deploys", script: "failed-deploys" },
        { id: "draft", script: "draft-deploys" },
      ])
    );
    let approved = false;
    server.use(
      http.get("*/api/agents/:name/heartbeat/sources", () =>
        HttpResponse.json({
          agent: agent.name,
          scripts_enabled: true,
          limits: { max_per_agent: 16, max_items: 20 },
          kinds: [],
          scripts: [
            {
              name: "failed-deploys",
              executable: true,
              sha256: SCRIPT_SHA,
              approved,
              approved_sha256: approved ? SCRIPT_SHA : null,
            },
            // Without the exec bit it can't run, so there is nothing to approve yet.
            {
              name: "draft-deploys",
              executable: false,
              sha256: SCRIPT_SHA,
              approved: false,
              approved_sha256: null,
            },
          ],
        })
      ),
      http.post("*/api/agents/:name/heartbeat/scripts/:script/approve", () => {
        approved = true;
        return HttpResponse.json({
          script: "failed-deploys",
          sha256: SCRIPT_SHA,
          approved_at: new Date().toISOString(),
        });
      })
    );
    const pending = { status: "pending_first_poll", failure_streak: 0, last_item_count: 0 };
    seedAgentInstanceMock([
      agentInstanceFixture({
        agent_name: agent.name,
        state: "paused",
        pause_reason: "manual",
        sources: [
          { ...pending, id: "deploys" },
          { ...pending, id: "draft" },
        ],
      }),
    ]);
    const user = userEvent.setup();
    renderEditor(<AgentCheckInsEditor {...props()} />);

    // One notice, for the script that can run; the paused place can still approve it.
    const notice = await screen.findByTestId("check-in-script-approval");
    expect(notice).toHaveTextContent("Approve failed-deploys to let it run");
    expect(notice).toHaveTextContent("Approve it now and it runs as soon as you resume");
    expect(screen.getAllByTestId("check-in-script-approval")).toHaveLength(1);
    expect(screen.getByText("1 needs your approval")).toBeInTheDocument();
    const [row, draft] = screen.getAllByTestId("check-in-source-row");
    expect(row).toHaveTextContent("Needs your approval");
    // Without its exec bit it can't run, so it says that rather than asking for approval.
    expect(draft).toHaveTextContent("Can't run: the file isn't executable");
    // Rows only report; the notice owns Approve.
    expect(within(row!).queryByRole("button", { name: "Approve" })).toBeNull();

    await user.click(within(notice).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(row).toHaveTextContent("Approved · runs at the next check-in"));
    expect(screen.queryByTestId("check-in-script-approval")).toBeNull();
  });

  it.each([
    {
      name: "scripts are off",
      status: "pending_first_poll",
      scriptsEnabled: false,
      script: { executable: true, approved: false, approved_sha256: null },
      label: "Scripts are turned off",
    },
    {
      name: "scripts are off after an unapproved check",
      status: "unapproved",
      scriptsEnabled: false,
      script: { executable: true, approved: false, approved_sha256: null },
      label: "Scripts are turned off",
    },
    {
      name: "an approved script lost its exec bit",
      status: "pending_first_poll",
      scriptsEnabled: true,
      script: { executable: false, approved: true, approved_sha256: SCRIPT_SHA },
      label: "Can't run: the file isn't executable",
    },
    {
      name: "an unapproved check read a file without its exec bit",
      status: "unapproved",
      scriptsEnabled: true,
      script: { executable: false, approved: false, approved_sha256: null },
      label: "Can't run: the file isn't executable",
    },
  ])(
    "Should promise nothing that can't run when $name",
    async ({ status, scriptsEnabled, script, label }) => {
      serveHeartbeat(sourcesPayload([{ id: "deploys", script: "failed-deploys" }]));
      server.use(
        http.get("*/api/agents/:name/heartbeat/sources", () =>
          HttpResponse.json({
            agent: agent.name,
            scripts_enabled: scriptsEnabled,
            limits: { max_per_agent: 16, max_items: 20 },
            kinds: [],
            scripts: [{ name: "failed-deploys", sha256: SCRIPT_SHA, ...script }],
          })
        )
      );
      seedAgentInstanceMock([
        agentInstanceFixture({
          agent_name: agent.name,
          sources: [{ id: "deploys", status, failure_streak: 0, last_item_count: 0 }],
        }),
      ]);
      renderEditor(<AgentCheckInsEditor {...props()} />);

      const row = await screen.findByTestId("check-in-source-row");
      await waitFor(() => expect(row).toHaveTextContent(label));
      expect(screen.queryByTestId("check-in-script-approval")).toBeNull();
      expect(screen.queryByText(/needs your approval/i)).toBeNull();
    }
  );

  it("Should ask again when scripts were turned back on after a disabled check", async () => {
    serveHeartbeat(sourcesPayload([{ id: "deploys", script: "failed-deploys" }]));
    server.use(
      http.get("*/api/agents/:name/heartbeat/sources", () =>
        HttpResponse.json({
          agent: agent.name,
          scripts_enabled: true,
          limits: { max_per_agent: 16, max_items: 20 },
          kinds: [],
          scripts: [
            {
              name: "failed-deploys",
              executable: true,
              sha256: SCRIPT_SHA,
              approved: false,
              approved_sha256: null,
            },
          ],
        })
      )
    );
    // The last check ran while scripts were off; the stored status still says so.
    seedAgentInstanceMock([
      agentInstanceFixture({
        agent_name: agent.name,
        sources: [{ id: "deploys", status: "disabled", failure_streak: 0, last_item_count: 0 }],
      }),
    ]);
    renderEditor(<AgentCheckInsEditor {...props()} />);

    expect(await screen.findByTestId("check-in-script-approval")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId("check-in-source-row")).toHaveTextContent("Needs your approval")
    );
  });

  it("Should open a custom schedule in Advanced only", async () => {
    serveHeartbeat(
      heartbeatPayload({
        frontmatter: {
          version: 1,
          enabled: true,
          preferences: { min_interval: "45m" },
          context: {},
          check_ins: {},
          actions: [],
        },
      })
    );
    renderEditor(<AgentCheckInsEditor {...props()} />);
    expect(await screen.findByText(/has settings the editor can't show/)).toBeTruthy();
    expect(screen.queryByText("How often")).toBeNull();
  });

  // Invariant (U6/U7): the form edits what check-ins may change and their actions, and a save that
  // changes that block approves it only after the operator saw it and confirmed.
  describe("check-in changes and authority", () => {
    const OVERRIDES = { github: ["get_item", "search_items"], linear: ["list_issues"] };
    function expectOverrides(container: HTMLElement) {
      const view = within(container);
      for (const [server, tools] of Object.entries(OVERRIDES)) {
        for (const tool of tools) expect(view.getByText(`${server}: ${tool}`)).toBeTruthy();
      }
      expect(view.getByText("Treated as read-only")).toBeTruthy();
      expect(
        view.getByText(
          "These tools can run in check-ins without being listed under What it can change."
        )
      ).toBeTruthy();
      expect(view.queryByText("Nothing, reads only")).toBeNull();
    }

    const NONE = { digest: "", status: "none", check_ins: {}, actions: [] };

    function serveTools() {
      const tool = (tool_id: string, title: string, kind: string, server?: string) => ({
        descriptor: {
          tool_id,
          display_title: title,
          access: "write",
          check_in_writable: true,
          backend: { kind, mcp_server: server },
        },
      });
      server.use(
        http.get("*/api/tools", ({ request }) => {
          if (new URL(request.url).searchParams.get("view") !== "summary") {
            return HttpResponse.json({ error: "Expected the tool summary." }, { status: 400 });
          }
          return HttpResponse.json({
            tools: [
              tool("compozy__notify", "Notify", "native_go"),
              tool("mcp__github__add_label", "Add a label", "mcp", "github"),
            ],
          });
        })
      );
    }

    function serveValidate(authority: AgentHeartbeatPayload["authority"]) {
      server.use(
        http.post("*/api/agents/:name/heartbeat/validate", () =>
          HttpResponse.json(heartbeatPayload({ authority }))
        )
      );
    }

    function captureWrites() {
      const writes: { body: string; approve_authority_sha256?: string }[] = [];
      server.use(
        http.put("*/api/agents/:name/heartbeat", async ({ request }) => {
          writes.push((await request.json()) as (typeof writes)[number]);
          return HttpResponse.json({ heartbeat: heartbeatPayload({ authority: NONE }) });
        })
      );
      return writes;
    }

    beforeEach(() => {
      seedAgentInstanceMock([
        agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
      ]);
      serveTools();
    });

    it.each([
      ["Approve and save", "sha-new"],
      ["Save without approving", undefined],
    ])("Should show a changed block before saving, then %s [UT-043]", async (choice, approved) => {
      serveHeartbeat(heartbeatPayload({ authority: NONE }));
      serveValidate({
        digest: "sha-new",
        status: "unapproved",
        check_ins: { allow_writes: ["mcp__github__add_label"] },
        read_only_tools: OVERRIDES,
        actions: [],
      });
      const writes = captureWrites();
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);

      await user.click(await screen.findByRole("button", { name: "Advanced permissions" }));
      expect(await screen.findByText("Nothing, reads only")).toBeTruthy();
      await user.click(await screen.findByRole("switch", { name: "Add a label · github" }));
      await user.click(screen.getByRole("button", { name: "Save" }));

      const dialog = await screen.findByRole("dialog", { name: "Approve these check-in changes?" });
      expect(within(dialog).getByText("mcp__github__add_label")).toBeTruthy();
      expectOverrides(dialog);
      expect(writes).toHaveLength(0);
      await user.click(within(dialog).getByRole("button", { name: choice }));

      await waitFor(() => expect(writes).toHaveLength(1));
      expect(writes[0]?.body).toContain('allow_writes:\n    - "mcp__github__add_label"');
      expect(writes[0]?.approve_authority_sha256).toBe(approved);
    });

    it("Should save actions from the form, the auto-accept switch included [UT-043]", async () => {
      serveHeartbeat(heartbeatPayload({ authority: NONE }));
      serveValidate({ ...NONE, digest: "sha-ok", status: "approved" });
      const writes = captureWrites();
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);

      await user.click(await screen.findByRole("button", { name: "Advanced permissions" }));
      await user.click(await screen.findByRole("button", { name: "Add action" }));
      await user.type(screen.getByLabelText("Title"), "Triage new issues");
      await user.type(screen.getByLabelText("Instructions"), "Label each new issue.");
      await user.click(screen.getByRole("switch", { name: "Do it without asking me" }));
      await user.click(screen.getByRole("button", { name: "Save" }));

      await waitFor(() => expect(writes).toHaveLength(1));
      expect(writes[0]?.body).toContain(
        [
          "actions:",
          '  - id: "action"',
          '    title: "Triage new issues"',
          '    instructions: "Label each new issue."',
          "    auto_accept: true",
        ].join("\n")
      );
      expect(screen.queryByRole("dialog")).toBeNull();
    });

    it.each([{ allowWrites: [] }, { allowWrites: ["compozy__notify"] }])(
      "Should ask for approval of a waiting block and approve its exact digest [UT-043]",
      async ({ allowWrites }) => {
        serveHeartbeat(
          heartbeatPayload({
            authority: {
              digest: "sha-old",
              status: "unapproved",
              check_ins: { allow_writes: allowWrites },
              read_only_tools: OVERRIDES,
              actions: [
                { id: "triage", title: "Triage", instructions: "Label them.", auto_accept: true },
              ],
            },
          })
        );
        const approvals: unknown[] = [];
        server.use(
          http.post("*/api/agents/:name/heartbeat/authority/approve", async ({ request }) => {
            approvals.push(await request.json());
            return new HttpResponse(null, { status: 204 });
          })
        );
        const user = userEvent.setup();
        renderEditor(<AgentCheckInsEditor {...props()} />);

        const notice = await screen.findByRole("region", {
          name: "Check-in changes need your approval",
        });
        expectOverrides(notice);
        if (allowWrites.length > 0)
          expect(within(notice).getByText("compozy__notify")).toBeTruthy();
        expect(within(notice).getByText("Label them.", { exact: false })).toBeTruthy();
        await user.click(within(notice).getByRole("button", { name: "Approve" }));

        await waitFor(() => expect(approvals).toEqual([{ sha256: "sha-old" }]));
      }
    );

    it("Should declutter check-in write/action prose into HelpTips without nesting HelpTip inside label, and collapse CheckInAdvancedPermissions by default", async () => {
      serveHeartbeat(heartbeatPayload({ authority: NONE }));
      const user = userEvent.setup();
      const { container, unmount } = renderEditor(<AgentCheckInsEditor {...props()} />);

      const advancedToggle = await screen.findByRole("button", { name: "Advanced permissions" });
      expect(advancedToggle).toHaveAttribute("aria-expanded", "false");
      await user.click(advancedToggle);
      expect(advancedToggle).toHaveAttribute("aria-expanded", "true");
      expect(await screen.findByRole("button", { name: "About what it can change" })).toBeVisible();
      expect(screen.getByRole("button", { name: "About check-in actions" })).toBeVisible();
      expect(screen.queryByText(/Check-ins run unattended\./)).toBeNull();
      expect(screen.queryByText(/What a check-in can propose doing\./)).toBeNull();

      await user.click(screen.getByRole("button", { name: "Add action" }));
      expect(screen.getByRole("button", { name: "About running without asking" })).toBeVisible();
      expect(screen.getByRole("switch", { name: "Do it without asking me" })).toBeVisible();
      expect(
        screen.queryByText(/Runs in the agent's main session with its own permissions\./)
      ).toBeNull();
      expect(container.querySelectorAll('label [data-slot="help-tip"]')).toHaveLength(0);
      unmount();

      const emptyModel = {
        settings: { authority: { writes: [], actions: [] } },
        authority: { writeTools: [], toolsState: "ready", writeWarnings: [] },
        document: { form: { authority: { writes: [], actions: [] } }, setForm: vi.fn() },
      } as unknown as Parameters<typeof CheckInAdvancedPermissions>[0]["model"];
      const advanced = render(<CheckInAdvancedPermissions disabled={false} model={emptyModel} />);
      const toggle = advanced.getByRole("button", { name: "Advanced permissions" });
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      await user.click(toggle);
      expect(toggle).toHaveAttribute("aria-expanded", "true");
      expect(advanced.getByText("Nothing, reads only")).toBeVisible();
      expect(advanced.container.querySelectorAll('label [data-slot="help-tip"]')).toHaveLength(0);
    });
  });

  describe("UT-030 check-in decisions", () => {
    it("Should localize known proposal kinds and keep custom names readable", () => {
      const data = routineFixture("released");
      const kinds = ["stale_sessions", "review_pending-tasks"].map(kind => ({
        kind,
        picked: 1,
        seen: 2,
        ignored: 0,
        pick_rate: 0.5,
      }));
      const routine = (
        <CheckInRoutine
          data={{ ...data, kinds }}
          failed={false}
          onRetry={vi.fn()}
          onChange={vi.fn()}
          onRelease={vi.fn()}
          releasing={false}
          readOnly
        />
      );
      const view = render(<LocaleProvider locale="en">{routine}</LocaleProvider>);
      expect(screen.getByText("Stale sessions")).toBeVisible();
      expect(screen.getByText("review pending tasks")).toBeVisible();
      view.rerender(<LocaleProvider locale="pt-BR">{routine}</LocaleProvider>);
      expect(screen.getByText("Sessões inativas")).toBeVisible();
    });
    it("Should hide unknown savings, release a held kind and route model changes to Roles", async () => {
      serveHeartbeat(heartbeatPayload());
      const instance = agentInstanceFixture({
        agent_name: agent.name,
        last_wake_at: new Date().toISOString(),
      });
      seedAgentInstanceMock([instance]);
      let released = false;
      server.use(
        http.get("*/api/agent-instances/:id/proposal-kinds", () =>
          HttpResponse.json(routineFixture(released ? "released" : "unpriced"))
        ),
        http.post(
          "*/api/agent-instances/:id/proposal-kinds/:kind/release",
          ({ params, request }) => {
            released =
              params.id === instance.id &&
              params.kind === "calendar" &&
              new URL(request.url).searchParams.get("profile") === instance.profile_name;
            return HttpResponse.json(routineFixture(released ? "released" : "unpriced"));
          }
        )
      );
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);
      expect(await screen.findByText(/Uses Haiku 5.5 for routine checks/)).toBeVisible();
      expect(screen.queryByText(/cheaper than/)).toBeNull();
      expect(screen.getByText("Picked 25% · 2 of 8 seen")).toBeVisible();
      expect(
        screen.getByText(/^Slower, because you did not answer the last 2\. Until/)
      ).toBeVisible();
      await user.click(screen.getByRole("button", { name: "Return to normal pace" }));
      await waitFor(() =>
        expect(screen.queryByRole("button", { name: "Return to normal pace" })).toBeNull()
      );
      expect(released).toBe(true);
      expect(await screen.findByText("About 90% cheaper than Opus 5.6.")).toBeVisible();
      await user.click(screen.getByRole("button", { name: "Change" }));
      expect(navigateMock).toHaveBeenCalledWith({ to: "/settings/roles" });
    });
    it("Should preserve the token cap and resume only the selected agent", async () => {
      serveHeartbeat(heartbeatPayload());
      const instance = {
        ...monthlyLimitFixture,
        agent_name: agent.name,
        last_wake_at: new Date().toISOString(),
      };
      seedAgentInstanceMock([instance]);
      const writes: unknown[] = [];
      let current = instance;
      server.use(
        http.patch("*/api/agent-instances/:id", async ({ request }) => {
          writes.push(await request.json());
          current = {
            ...current,
            monthly_budget: { ...monthlyLimitFixture.monthly_budget!, usd: 12.5 },
          };
          return HttpResponse.json({ instance: current });
        }),
        http.post("*/api/agent-instances/:id/resume", ({ params }) => {
          writes.push(params.id);
          current = {
            ...current,
            monthly_budget: { ...current.monthly_budget!, paused: false, resumed: true },
          };
          seedAgentInstanceMock([current]);
          return HttpResponse.json({ instance: current });
        })
      );
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);
      expect(await screen.findByText(/At least \$6\.75/)).toBeVisible();
      const field = screen.getByLabelText("Monthly spend (USD)");
      await user.clear(field);
      await user.type(field, "12.5");
      await user.click(screen.getByRole("button", { name: "Save monthly limits" }));
      await waitFor(() =>
        expect(writes).toEqual([{ monthly_budget: { tokens: 10000, usd: 12.5 } }])
      );
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "Resume this agent" })).toBeEnabled()
      );
      await user.click(screen.getByRole("button", { name: "Resume this agent" }));
      await waitFor(() => expect(writes[1]).toBe(instance.id));
      await waitFor(() =>
        expect(screen.queryByRole("button", { name: "Resume this agent" })).toBeNull()
      );
    });
    it("Should show the agent model after fallback and keep event sources outside schedule modes", async () => {
      serveHeartbeat(heartbeatPayload());
      const instance = agentInstanceFixture({
        agent_name: agent.name,
        last_wake_at: new Date().toISOString(),
      });
      seedAgentInstanceMock([instance]);
      const trigger = {
        id: "evt",
        event: "ext.github.push",
        name: "Repository changes",
        profile_name: instance.profile_name,
        target_kind: "agent_instance",
        scope: "workspace",
        workspace_id: instance.workspace_id,
        agent_name: agent.name,
      };
      server.use(
        http.get("*/api/agent-instances/:id/proposal-kinds", () =>
          HttpResponse.json(routineFixture("fallback"))
        ),
        http.get("*/api/automation/triggers", () =>
          HttpResponse.json({
            triggers: [
              trigger,
              { ...trigger, id: "other", agent_name: "other", name: "Private event" },
            ],
            page: { has_more: false, total: 2, limit: 50 },
          })
        )
      );
      renderEditor(<AgentCheckInsEditor {...props()} />);
      expect(
        await screen.findByText(/Routine checks use the agent’s own model, Opus 5.6/)
      ).toBeVisible();
      const events = within(await screen.findByRole("region", { name: "Event sources" }));
      expect(events.getByText("Repository changes")).toBeVisible();
      expect(events.getByText(/Only schedules can start work/)).toBeVisible();
      expect(events.queryByText("Private event")).toBeNull();
      expect(events.queryByText("Do the work")).toBeNull();
    });
  });

  describe("IT-008 schedules, active days, paired daily budget, read preview and remediation", () => {
    it("Should edit active days and active hours via ActiveDaysPicker and TimePicker with zero native time inputs [IT-008]", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
      ]);
      const bodies: string[] = [];
      server.use(
        http.put("*/api/agents/:name/heartbeat", async ({ request }) => {
          const { body } = (await request.json()) as { body: string };
          bodies.push(body);
          return HttpResponse.json({ heartbeat: heartbeatPayload({ digest: "beat-2" }) });
        })
      );
      const user = userEvent.setup();
      const { container } = renderEditor(<AgentCheckInsEditor {...props()} />);

      expect(await screen.findByTestId("check-ins-active-days-picker")).toBeInTheDocument();
      expect(screen.getByTestId("check-ins-start-time-picker")).toBeInTheDocument();
      expect(screen.getByTestId("check-ins-end-time-picker")).toBeInTheDocument();
      expect(container.querySelectorAll('input[type="time"]')).toHaveLength(0);

      await user.click(
        within(screen.getByTestId("check-ins-active-days-picker")).getByRole("button", {
          name: "Weekdays",
        })
      );
      await user.click(screen.getByTestId("check-ins-start-time-picker"));
      await user.click(screen.getByRole("button", { name: "09" }));
      await user.click(screen.getByRole("button", { name: "Done" }));

      await user.click(screen.getByRole("button", { name: "Save" }));
      await waitFor(() => expect(bodies).toHaveLength(1));
      expect(bodies[0]).toContain("active_days: [mon, tue, wed, thu, fri]");
      expect(bodies[0]).toContain('start: "09:00"');
    });

    it("Should preserve unchanged token/USD caps on partial daily budget edits, show one canonical Alert for unpriced holds, and surface 409 uncertain history [IT-008]", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({
          agent_name: agent.name,
          state: "paused",
          pause_reason: "daily_budget",
          daily_budget: { usd: 5, tokens: 250000 },
          daily_budget_usage: {
            day: "2026-10-07",
            tokens: 180000,
            known_usd: "4.60",
            has_unpriced_usage: true,
          },
          last_wake_at: new Date().toISOString(),
        }),
      ]);
      const patches: unknown[] = [];
      let failConflict = false;
      server.use(
        http.patch("*/api/agent-instances/:id", async ({ request }) => {
          const payload = (await request.json()) as Record<string, unknown>;
          patches.push(payload);
          if (failConflict) {
            return HttpResponse.json(
              { error: "Earlier usage rows from today are uncertain." },
              { status: 409 }
            );
          }
          const rawBudget = payload.daily_budget as
            | { usd?: number | null; tokens?: number | null }
            | null
            | undefined;
          const normalizedBudget =
            rawBudget && (typeof rawBudget.usd === "number" || typeof rawBudget.tokens === "number")
              ? {
                  ...(typeof rawBudget.usd === "number" ? { usd: rawBudget.usd } : {}),
                  ...(typeof rawBudget.tokens === "number" ? { tokens: rawBudget.tokens } : {}),
                }
              : undefined;
          const updatedInstance = agentInstanceFixture({
            agent_name: agent.name,
            daily_budget: normalizedBudget,
          });
          seedAgentInstanceMock([updatedInstance]);
          return HttpResponse.json({
            instance: updatedInstance,
          });
        })
      );
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);

      expect(await screen.findByTestId("daily-budget-card")).toBeInTheDocument();
      // Single canonical Alert for unpriced/budget pause (right rail meter never duplicates Alert).
      expect(screen.getAllByTestId("budget-hold-alert")).toHaveLength(1);
      expect(screen.getByTestId("budget-hold-alert")).toHaveTextContent(
        "unpriced model usage under a USD cap"
      );

      // Switching USD preset preserves existing token cap.
      await user.click(screen.getByRole("button", { name: "$10/day" }));
      await user.click(screen.getByRole("button", { name: "Save budget" }));
      await waitFor(() => expect(patches).toHaveLength(1));
      expect(patches[0]).toEqual({ daily_budget: { usd: 10, tokens: 250000 } });
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "Save budget" })).toBeDisabled()
      );

      // Remove all caps clears both dimensions together.
      await user.click(screen.getByRole("button", { name: "Remove all caps" }));
      await waitFor(() => expect(patches).toHaveLength(2));
      expect(patches[1]).toEqual({ daily_budget: { usd: null, tokens: null } });
      await waitFor(() => {
        expect(screen.getByRole("button", { name: "Remove all caps" })).toBeDisabled();
        expect(screen.getByRole("button", { name: "$5/day" })).toBeEnabled();
      });

      // 409 uncertain history renders dedicated conflict Alert without breaking state.
      failConflict = true;
      await user.click(screen.getByRole("button", { name: "$5/day" }));
      await user.click(screen.getByRole("button", { name: "Save budget" }));
      expect(await screen.findByTestId("budget-conflict-alert")).toHaveTextContent(
        "Earlier usage rows from today are uncertain."
      );
    });

    it.each([
      ["en", "$10/day", "Save budget", "Saved daily budget: $10.00/day · 250,000 tokens/day"],
      [
        "pt-BR",
        "US$ 10/dia",
        "Salvar orçamento",
        "Orçamento diário salvo: US$ 10,00/dia · 250.000 tokens/dia",
      ],
    ] as const)("Should confirm a saved budget in %s", async (locale, preset, save, message) => {
      const success = vi.spyOn(toast, "success");
      const user = userEvent.setup();
      render(
        <LocaleProvider locale={locale}>
          <CheckInBudgetCard
            instance={agentInstanceFixture({ daily_budget: { usd: 5, tokens: 250000 } })}
            onSave={async () => undefined}
            readOnly={false}
            saving={false}
          />
        </LocaleProvider>
      );
      await user.click(screen.getByRole("button", { name: preset }));
      await user.click(screen.getByRole("button", { name: save }));

      await waitFor(() => expect(success).toHaveBeenCalledOnce());
      expect(String(success.mock.calls[0]?.[0]).replace(/\s/g, " ")).toBe(message);
      success.mockRestore();
    });

    it("Should run isolated Preview read showing read_evidence, unsatisfied_reads, preview_summary, preview_proposals and Zero writes [IT-008]", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
      ]);
      const checkPayloads: unknown[] = [];
      server.use(
        http.post("*/api/agent-instances/:id/check", async ({ request }) => {
          const body = await request.json();
          checkPayloads.push(body);
          return HttpResponse.json({ gate: "would_run", occurrence_id: "occ-preview-1" });
        }),
        http.get("*/api/agent-instances/:id/occurrences/occ-preview-1", () =>
          HttpResponse.json({
            state: "finished",
            result: "incomplete_read",
            read_status: "incomplete_read",
            read_evidence: [
              {
                read_id: "gcal-today",
                tool_id: "mcp__gcal__list_events",
                resource_ref: "primary calendar",
                summary: "4 events today",
                complete: true,
                call_seq: 1,
                baseline_ref: "2026-10-07T08:00:00Z",
              },
            ],
            unsatisfied_reads: [
              { read_id: "ana-thread", reason: "gmail read returned paginated partial page" },
            ],
            preview_summary: {
              title: "Morning brief (draft)",
              body: "4 meetings on primary calendar; Gmail thread incomplete.",
            },
            preview_proposals: [
              {
                title: "Send reminder",
                body: "Follow up once Gmail completes.",
              },
            ],
            tool_calls: [
              {
                seq: 1,
                tool_id: "mcp__gcal__list_events",
                mcp_server: "gcal",
                access: "read",
                decision: "allowed",
                outcome: "ok",
                duration_ms: 140,
                matched_read_ids: ["gcal-today"],
              },
            ],
          })
        )
      );
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);

      const verifyCard = await screen.findByTestId("test-and-verify-card");
      expect(verifyCard).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Preview read" }));

      const result = await screen.findByTestId("preview-read-result");
      expect(checkPayloads).toEqual([{ mode: "read_preview" }]);
      expect(result).toHaveTextContent("Zero writes");
      expect(result).toHaveTextContent("Incomplete read");
      expect(result).toHaveTextContent("primary calendar");
      expect(result).toHaveTextContent("4 events today");
      expect(screen.getByTestId("preview-incomplete-read-alert")).toHaveTextContent("ana-thread");
      expect(screen.getByTestId("preview-read-summary")).toHaveTextContent("Morning brief (draft)");
      expect(screen.getByTestId("preview-read-proposals")).toHaveTextContent("Send reminder");
    });

    it("Should render triage_remediation Alert naming current and suggested providers and navigate to runtime settings [IT-008]", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({
          agent_name: agent.name,
          workspace_id: "",
          scope: "@user",
          triage_remediation: {
            code: "triage_unsupported",
            current_provider: "cursor",
            suggested_providers: ["claude", "codex"],
          },
          last_wake_at: new Date().toISOString(),
        }),
      ]);
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);

      const banner = await screen.findByTestId("triage-remediation-banner");
      expect(banner).toHaveTextContent("Cursor cannot run read-only background check-ins");
      expect(banner).toHaveTextContent("Claude, Codex");

      // User-scoped instance collapses Workspace health checks by default.
      expect(screen.getByTestId("workspace-health-checks-toggle")).toHaveAttribute(
        "aria-expanded",
        "false"
      );

      await user.click(within(banner).getByRole("button", { name: "Open runtime settings" }));
      expect(navigateMock).toHaveBeenCalledWith({
        to: "/agents/$name",
        params: { name: agent.name },
        search: {},
      });
    });

    it("Should select built-in tools by localized title and save the tool ID", async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      const tool = (tool_id: string, title: string) => ({
        tool_id,
        title,
        backend: "extension",
        access: "read",
        check_in_writable: false,
      });
      const read = {
        id: "read-1",
        tool: "ext__open_design__lint_artifact",
        require_complete: true,
      };
      const list = (
        <ScheduleRequiredReadsList
          reads={[read]}
          readTools={[
            tool(read.tool, "Lint design artifact"),
            tool("ext__vendor__panel_read", "Vendor panel"),
          ]}
          disabled={false}
          onChange={onChange}
        />
      );
      const view = render(<LocaleProvider locale="en">{list}</LocaleProvider>);
      const select = screen.getByRole("combobox", { name: "Read tool" });
      expect(select).toHaveTextContent("Lint design artifact");
      view.rerender(<LocaleProvider locale="pt-BR">{list}</LocaleProvider>);
      expect(select).toHaveTextContent("Verificar o artefato de design");
      expect(onChange).not.toHaveBeenCalled();
      await user.click(select);
      expect(await screen.findByRole("option", { name: "Vendor panel" })).toBeVisible();
      await user.click(screen.getByRole("option", { name: "Vendor panel" }));
      expect(onChange).toHaveBeenCalledWith([{ ...read, tool: "ext__vendor__panel_read" }]);
    });

    it("Should wait for the schedules and read one without a zone in the automation zone [IT-008]", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
      ]);
      let answer = () => {};
      const held = new Promise<void>(resolve => {
        answer = resolve;
      });
      server.use(
        compozyApiMock.get("/api/settings/automation", () =>
          HttpResponse.json({
            ...settingsAutomationSectionFixture,
            config: { ...settingsAutomationSectionFixture.config, timezone: "Asia/Kolkata" },
          })
        ),
        http.get("*/api/automation/jobs", async () => {
          await held;
          return HttpResponse.json({
            jobs: [
              {
                id: "job-inherits",
                name: "Morning calendar brief",
                enabled: true,
                source: "dynamic",
                scope: "workspace",
                workspace_id: "ws-compozy",
                target_kind: "agent_instance",
                agent_name: agent.name,
                schedule: { mode: "cron", expr: "0 8 * * 1-5" },
                prompt: "Summarize today's meetings.",
                created_at: "2026-10-01T00:00:00Z",
                updated_at: "2026-10-01T00:00:00Z",
              },
            ],
            page: { has_more: false, limit: 50, total: 1 },
          });
        })
      );
      renderEditor(<AgentCheckInsEditor {...props()} />);

      expect(await screen.findByText("Loading schedules")).toBeInTheDocument();
      expect(screen.queryByText("No schedules yet")).toBeNull();
      answer();

      const row = await screen.findByTestId("check-in-schedule-row-job-inherits");
      await waitFor(() => expect(row).toHaveTextContent("08:00 · Asia/Kolkata"));
      expect(screen.queryByText("Loading schedules")).toBeNull();
    });

    it("Should say that there are no schedules only after the read, and offer one action", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
      ]);
      const read = createDeferred<void>();
      server.use(
        http.get("*/api/automation/jobs", async () => {
          await read.promise;
          return HttpResponse.json({ jobs: [], page: { has_more: false, limit: 50, total: 0 } });
        })
      );
      renderEditor(<AgentCheckInsEditor {...props()} />);

      expect(await screen.findByText("Loading schedules")).toBeInTheDocument();
      expect(screen.queryByText("No schedules yet")).toBeNull();
      expect(screen.queryByRole("button", { name: "Add schedule" })).toBeNull();

      read.resolve();
      expect(await screen.findByText("No schedules yet")).toBeVisible();
      expect(screen.getByRole("button", { name: "Add schedule" })).toBeEnabled();
      expect(screen.queryByText("Loading schedules")).toBeNull();
    });

    it("Should list scheduled agent_instance jobs with last_read_status and create a schedule from CheckInScheduleModal [IT-008]", async () => {
      serveHeartbeat(heartbeatPayload());
      seedAgentInstanceMock([
        agentInstanceFixture({ agent_name: agent.name, last_wake_at: new Date().toISOString() }),
      ]);
      const reportJob = {
        id: "job-morning",
        name: "Morning calendar brief",
        enabled: true,
        source: "dynamic",
        scope: "workspace",
        workspace_id: "ws-compozy",
        target_kind: "agent_instance",
        agent_name: agent.name,
        schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/Sao_Paulo" },
        delivery_mode: "report_always",
        respect_quiet_window: false,
        last_read_status: "incomplete_read",
        prompt: "Summarize today's meetings.",
        created_at: "2026-10-01T00:00:00Z",
        updated_at: "2026-10-01T00:00:00Z",
      };
      const createdJobs: unknown[] = [];
      server.use(
        http.get("*/api/automation/jobs", () =>
          HttpResponse.json({
            jobs: [
              reportJob,
              {
                ...reportJob,
                id: "job-act",
                name: "Send the report",
                delivery_mode: "act",
                last_run: { id: "run-act", status: "failed" },
              },
              {
                ...reportJob,
                id: "job-new-act",
                name: "Prepare the report",
                delivery_mode: "act",
                last_read_status: null,
              },
            ],
            page: { has_more: false, limit: 50, total: 3 },
          })
        ),
        http.post("*/api/automation/jobs", async ({ request }) => {
          const payload = await request.json();
          createdJobs.push(payload);
          return HttpResponse.json(
            {
              job: {
                id: "job-new",
                enabled: true,
                source: "dynamic",
                created_at: "2026-10-07T00:00:00Z",
                updated_at: "2026-10-07T00:00:00Z",
                ...(payload as Record<string, unknown>),
              },
            },
            { status: 201 }
          );
        })
      );
      const user = userEvent.setup();
      renderEditor(<AgentCheckInsEditor {...props()} />);

      const row = await screen.findByTestId("check-in-schedule-row-job-morning");
      expect(row).toHaveTextContent("Morning calendar brief");
      expect(screen.getByTestId("check-in-schedule-status-job-morning")).toHaveTextContent(
        "Incomplete read"
      );

      const actStatus = screen.getByTestId("check-in-schedule-status-job-act");
      const newStatus = screen.getByTestId("check-in-schedule-status-job-new-act");
      expect(actStatus).toHaveTextContent("Last run failed");
      expect(screen.getByTestId("check-in-schedule-row-job-act")).not.toHaveTextContent(
        "Incomplete read"
      );
      expect(newStatus).toHaveTextContent("No runs yet");
      const previous = getLocalePreference();
      try {
        act(() => setLocalePreference("pt-BR"));
        expect(actStatus).toHaveTextContent("Última execução falhou");
        expect(newStatus).toHaveTextContent("Nenhuma execução ainda");
      } finally {
        act(() => setLocalePreference(previous));
      }

      await user.click(
        within(screen.getByTestId("active-schedules-card")).getByRole("button", {
          name: "Add schedule",
        })
      );
      const modal = await screen.findByTestId("check-in-schedule-modal");
      await user.type(within(modal).getByLabelText("Name"), "Ana reply watch");
      const modes = within(modal).getByRole("radiogroup", { name: "Delivery mode" });
      expect(within(modes).getByRole("radio", { name: /Do the work/ })).toHaveAttribute(
        "aria-checked",
        "true"
      );
      expect(within(modes).getByRole("radio", { name: /Check quietly/ })).toBeEnabled();
      expect(within(modes).getByRole("radio", { name: /Always send a report/ })).toBeEnabled();
      await user.click(within(modal).getByRole("button", { name: "Save schedule" }));
      expect(within(modal).getByText("Enter an instruction for the agent.")).toBeVisible();
      expect(createdJobs).toHaveLength(0);
      await user.type(within(modal).getByLabelText("Instruction"), "Check for a reply from Ana.");
      await user.click(within(modal).getByRole("button", { name: "Add read" }));
      await user.clear(within(modal).getByLabelText("Read ID"));
      await user.type(within(modal).getByLabelText("Read ID"), "ana-thread");
      await user.type(within(modal).getByLabelText("Read tool"), "mcp__gmail__get_thread");
      await user.click(within(modal).getByRole("button", { name: "Save schedule" }));

      await waitFor(() => expect(createdJobs).toHaveLength(1));
      expect(createdJobs[0]).toMatchObject({
        name: "Ana reply watch",
        delivery_mode: "act",
        prompt: "Check for a reply from Ana.",
        agent_name: agent.name,
        target_kind: "agent_instance",
        target_instance_scope: "ws-compozy",
        required_reads: [
          { id: "ana-thread", tool: "mcp__gmail__get_thread", require_complete: true },
        ],
      });
    });
  });
});

describe("Memory", () => {
  const learned = {
    entry_digest: "sha256:learned",
    text: "- 2026-11-01 · Global · Use pnpm here",
    learned: true,
    session_id: "session-learned",
    turn_id: "turn-learned",
  };
  function documentFor(entries: (typeof learned)[], digest = "file-1") {
    return {
      digest,
      content: entries.map(entry => entry.text).join("\n"),
      entries,
      budget: { lines: entries.length, bytes: 100, max_lines: 200, max_bytes: 24576 },
    };
  }

  it("Should link a learned note to the exact source turn and report an unavailable index", async () => {
    const user = userEvent.setup();
    const doc = documentFor([learned]);
    server.use(
      http.get("*/api/agents/:name/memory", () =>
        HttpResponse.json({
          ...doc,
          content: "- [rule] Confirm first.\n\n" + doc.content,
          search_ready: false,
        })
      ),
      http.get("*/api/sessions/:id/owner", () =>
        HttpResponse.json({
          session_id: learned.session_id,
          workspace_id: "",
          workspace_name: "User",
        })
      )
    );
    renderEditor(<AgentMemoryEditor {...props()} />);
    const link = await screen.findByRole("link", { name: "View original message" });
    expect(link).toHaveAttribute(
      "href",
      `/agents/${encodeURIComponent(agent.name)}/sessions/session-learned?turn=turn-learned`
    );
    expect(within(link.closest("li")!).getByText(/Learned/)).toBeVisible();
    expect(screen.getByText("Search is not ready yet")).toBeVisible();
    await user.click(link);
    await waitFor(() =>
      expect(navigateMock).toHaveBeenCalledWith({
        to: "/agents/$name/sessions/$id",
        params: { name: agent.name, id: learned.session_id },
        search: { turn: learned.turn_id },
      })
    );
  });

  it("Should keep both learned notes and their unavailable sources", async () => {
    const user = userEvent.setup();
    const second = {
      ...learned,
      entry_digest: "sha256:second",
      text: "- 2026-11-02 · Global · Keep the changelog",
      session_id: "session-second",
      turn_id: "turn-second",
    };
    server.use(
      http.get("*/api/agents/:name/memory", () =>
        HttpResponse.json(documentFor([learned, second]))
      ),
      http.get("*/api/sessions/:id/owner", () =>
        HttpResponse.json({ code: "session_not_found" }, { status: 404 })
      )
    );
    renderEditor(<AgentMemoryEditor {...props()} />);
    const links = await screen.findAllByRole("link", { name: "View original message" });
    expect(links).toHaveLength(2);
    await user.click(links[0]!);
    expect(await screen.findByText("The original session is unavailable.")).toBeVisible();
    const remaining = screen.getByRole("link", { name: "View original message" });
    await waitFor(() => expect(remaining).not.toHaveAttribute("aria-disabled", "true"));
    await user.click(remaining);
    await waitFor(() =>
      expect(screen.getAllByText("The original session is unavailable.")).toHaveLength(2)
    );
    expect(screen.queryByRole("link", { name: "View original message" })).toBeNull();
    expect(screen.getByText("Keep the changelog")).toBeVisible();
    expect(screen.getByText("Use pnpm here")).toBeVisible();
    expect(navigateMock).not.toHaveBeenCalled();
  });

  it("Should search archived notes and forget the selected digest after confirmation", async () => {
    const user = userEvent.setup();
    const forgotten = vi.fn();
    let archive = documentFor([{ ...learned, text: learned.text + " · until 2026-11-12" }]);
    server.use(
      http.get("*/api/agents/:name/memory/archive", () => HttpResponse.json(archive)),
      http.delete("*/api/agents/:name/memory/entries/:digest", ({ params, request }) => {
        forgotten(params.digest, new URL(request.url).searchParams.get("profile"));
        archive = documentFor([], "file-2");
        return HttpResponse.json(archive);
      })
    );
    renderEditor(<AgentMemoryEditor {...props()} />);
    await user.click(await screen.findByRole("tab", { name: "Archive" }));
    expect(await screen.findByText("Use pnpm here")).toBeVisible();
    const search = screen.getByLabelText("Search notes");
    await user.type(search, "absent");
    expect(screen.queryByText("Use pnpm here")).toBeNull();
    await user.clear(search);
    await user.click(screen.getByRole("button", { name: "Delete" }));
    const hint = await screen.findByText(
      "The agent will not learn this again from the same message."
    );
    expect(forgotten).not.toHaveBeenCalled();
    await user.click(
      within(hint.closest<HTMLElement>('[role="dialog"], [role="alertdialog"]')!).getByRole(
        "button",
        { name: "Delete" }
      )
    );
    expect(await screen.findByText("No archived notes yet")).toBeVisible();
    expect(forgotten).toHaveBeenCalledWith(learned.entry_digest, "default");
  });

  it("Should save the learned note by digest and preserve its source", async () => {
    const user = userEvent.setup();
    const edited = vi.fn();
    let doc = documentFor([learned]);
    server.use(
      http.get("*/api/agents/:name/memory", () => HttpResponse.json(doc)),
      http.patch("*/api/agents/:name/memory/entries/:digest", async ({ params, request }) => {
        const body = (await request.json()) as { text: string };
        edited(params.digest, body);
        doc = documentFor(
          [{ ...learned, entry_digest: "sha256:updated", text: body.text }],
          "file-2"
        );
        return HttpResponse.json(doc);
      })
    );
    renderEditor(<AgentMemoryEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Edit note" }));
    const box = await screen.findByRole("textbox", { name: "Note" });
    await user.click(box);
    await user.keyboard("{Control>}a{/Control}");
    await user.click(screen.getByRole("button", { name: "Bold" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(edited).toHaveBeenCalledWith(learned.entry_digest, { text: "**Use pnpm here**" })
    );
    expect(await screen.findByRole("link", { name: "View original message" })).toBeVisible();
  });

  it("Should disable automatic memory only for the selected instance", async () => {
    const user = userEvent.setup();
    const saved = vi.fn();
    const instance = agentInstanceFixture({
      agent_name: agent.name,
      workspace_id: "",
      auto_memory_enabled: true,
    });
    seedAgentInstanceMock([instance]);
    server.use(
      http.patch("*/api/agent-instances/:id", async ({ params, request }) => {
        saved(
          params.id,
          new URL(request.url).searchParams.get("profile"),
          await request.clone().json()
        );
      })
    );
    renderEditor(<AgentMemoryEditor {...props()} />);
    const toggle = await screen.findByRole("switch", { name: /Automatic memory in/ });
    expect(toggle).toBeChecked();
    await user.click(toggle);
    await waitFor(() => expect(toggle).not.toBeChecked());
    expect(saved).toHaveBeenCalledWith(instance.id, "default", { auto_memory_enabled: false });
  });

  it("Should show where each note came from, and how full memory is", async () => {
    seedAgentMemoryMock("older\n", MEMORY);
    renderEditor(<AgentMemoryEditor {...props()} />);
    expect(await screen.findByText(/Learned in compozy/)).toBeTruthy();
    expect(screen.getByText("You wrote this")).toBeTruthy();
    expect(screen.getByText(/Stopped using this on/)).toBeTruthy();
    expect(screen.getByRole("img", { name: "Memory is 2% full" })).toBeTruthy();
    expect(screen.getByText("2 learned")).toBeTruthy();
    expect(screen.getByText("1 yours")).toBeTruthy();
  });

  it("Should label history as versions and roll back through the route", async () => {
    seedAgentMemoryMock("Old note\n", MEMORY);
    const user = userEvent.setup();
    renderEditor(<AgentMemoryEditor {...props()} />);
    expect(await screen.findByText("Current version")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Older versions" })).toBeVisible();
    expect(screen.getByText("Version 2")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Go back to Version 1" }));
    expect(await screen.findByText("Old note")).toBeTruthy();
    await waitFor(() => expect(screen.queryByText(/Learned in compozy/)).toBeNull());
  });

  it("Should say why it could not go back to a version, and keep the notes on screen", async () => {
    seedAgentMemoryMock("Old note\n", MEMORY);
    server.use(
      http.post("*/api/agents/:name/memory/rollback", () =>
        HttpResponse.json({ error: "Revision not found" }, { status: 404 })
      )
    );
    const failure = vi.spyOn(toast, "error");
    const user = userEvent.setup();
    renderEditor(<AgentMemoryEditor {...props()} />);
    await user.click(await screen.findByRole("button", { name: "Go back to Version 1" }));

    await waitFor(() =>
      expect(failure).toHaveBeenCalledWith("Couldn't restore MEMORY.md", {
        description: "Revision not found",
      })
    );
    expect(screen.getByText(/Learned in compozy/)).toBeInTheDocument();
    failure.mockRestore();
  });

  it("Should show the conflict with the reread content, and keep mine on the new digest", async () => {
    seedAgentMemoryMock(MEMORY);
    const user = userEvent.setup();
    renderEditor(<AgentMemoryEditor {...props()} />);
    await screen.findByText(/Learned in compozy/);
    seedAgentMemoryMock(MEMORY, `${MEMORY}Their new note\n`);

    await user.click(screen.getAllByRole("button", { name: "Remove note" })[0]!);
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("Triage Lead added a note while you were editing")).toBeTruthy();
    expect(screen.getByText('Adds "Their new note"')).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Keep mine" }));
    await waitFor(() =>
      expect(screen.queryByText("Triage Lead added a note while you were editing")).toBeNull()
    );
    expect(screen.queryByText(/Dispatch one executor/)).toBeNull();
  });

  it("Should say near budget at 90% and offer starters when empty", async () => {
    seedAgentMemoryMock(Array.from({ length: 182 }, (_, i) => `Note ${i}`).join("\n"));
    const near = renderEditor(<AgentMemoryEditor {...props()} />);
    expect(await screen.findByText("91%")).toBeTruthy();
    near.unmount();

    seedAgentMemoryMock();
    renderEditor(<AgentMemoryEditor {...props()} />);
    expect(await screen.findByText("Triage Lead hasn't learned anything yet")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Keep updates short" })).toBeTruthy();
  });

  it("Should save a note made into a rule as a rule line, and show rules alone under Rules", async () => {
    seedAgentMemoryMock(`- [rule] Ask before deploying.\n${MEMORY}`);
    const saved = vi.fn();
    // Records the write and falls through to the memory route.
    server.use(
      http.put("*/api/agents/:name/memory", async ({ request }) => {
        saved(await request.clone().json());
      })
    );
    const user = userEvent.setup();
    renderEditor(<AgentMemoryEditor {...props()} />);
    expect(await screen.findByText("Ask before deploying.")).toBeTruthy();
    expect(screen.getAllByText("Rule")).toHaveLength(1);
    expect(screen.getByText("2 yours")).toBeTruthy();

    const convert = screen.getAllByRole("button", { name: "Make it a rule" });
    await user.click(convert[convert.length - 1]!);
    expect(screen.getAllByText("Rule")).toHaveLength(2);
    expect(screen.getByText("1 unsaved change")).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Rules" }));
    expect(screen.getByText("Prefer short status updates.")).toBeTruthy();
    expect(screen.queryByText(/Dispatch one executor/)).toBeNull();

    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved).toHaveBeenCalledTimes(1));
    expect(saved.mock.calls[0]![0]).toMatchObject({
      content: `- [rule] Ask before deploying.\n${MEMORY.replace(
        "Prefer short status updates.",
        "- [rule] Prefer short status updates."
      )}`,
    });
  });

  it("Should stay editable when an extension owns the agent", async () => {
    seedAgentMemoryMock(MEMORY);
    renderEditor(<AgentMemoryEditor {...props({ readOnly: true })} />);
    expect(await screen.findByRole("button", { name: "Add a note" })).toBeTruthy();
  });

  it("Should keep the notes readable and unchangeable while a move holds the agent", async () => {
    seedAgentMemoryMock(MEMORY);
    renderEditor(<AgentMemoryEditor {...props({ readOnly: true })} locked />);
    expect(await screen.findByText("Prefer short status updates.")).toBeVisible();
    expect(screen.getByRole("button", { name: "Add a note" })).toBeDisabled();
  });

  it("Should move rule protection prose into HelpTip beside Rule badge and kind selector without nesting inside label", async () => {
    seedAgentMemoryMock(`- [rule] Ask before deploying.\n${MEMORY}`);
    const user = userEvent.setup();
    const { container } = renderEditor(<AgentMemoryEditor {...props()} />);
    expect(await screen.findByText("Ask before deploying.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "About protected rules" })).toBeVisible();
    expect(
      screen.queryByText(/Always-on agents can read a rule but cannot change or delete it\./)
    ).toBeNull();

    await user.click(screen.getByRole("button", { name: "Add a note" }));
    await user.click(screen.getByRole("button", { name: "Rule" }));
    expect(screen.getByRole("button", { name: "About rules" })).toBeVisible();
    expect(
      screen.queryByText(/Always-on agents can read a rule but cannot change or delete it\./)
    ).toBeNull();
    expect(container.querySelectorAll('label [data-slot="help-tip"]')).toHaveLength(0);
  });

  describe("Changes [UT-038]", () => {
    const deleted = memoryChangeFixture({
      id: "deleted",
      kind: "remove",
      before: ["Send the report on Friday."],
    });
    const changeOf = (title: string) =>
      screen
        .getAllByTestId("agent-memory-change")
        .find(row => within(row).queryByText(title) !== null)!;

    it("Should undo one change and keep the notes that came later", async () => {
      seedAgentMemoryMock(MEMORY);
      seedAgentMemoryChangesMock(
        memoryChangeFixture({
          id: "later",
          author: "agent",
          after: ["- 2026-10-31 · compozy · Dispatch one executor per issue."],
        }),
        deleted
      );
      const undone = vi.fn();
      server.use(
        http.post("*/api/agents/:name/memory/changes/:id/undo", ({ params, request }) => {
          undone(params.id, new URL(request.url).searchParams.get("profile"));
        })
      );
      const user = userEvent.setup();
      renderEditor(<AgentMemoryEditor {...props()} />);
      const list = await screen.findByRole("list", { name: "Memory changes" });
      expect(within(list).getAllByTestId("agent-memory-change")).toHaveLength(2);
      expect(within(changeOf("Note added")).getByText(/Triage Lead/)).toBeVisible();
      expect(
        within(changeOf("Note added")).getByText("Dispatch one executor per issue.")
      ).toBeVisible();
      const row = within(changeOf("Note deleted"));
      expect(row.getByText(/You/)).toBeVisible();
      expect(row.getByText("Send the report on Friday.")).toBeVisible();

      await user.click(row.getByRole("button", { name: "Undo: Note deleted" }));

      expect(await screen.findByText("You undid this change.")).toBeVisible();
      expect(undone).toHaveBeenCalledExactlyOnceWith("deleted", "default");
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "Undo: Note added" })).toBeEnabled()
      );
      expect(screen.queryByRole("button", { name: "Undo: Note deleted" })).toBeNull();
      expect(screen.getByText("Change undone")).toBeVisible();
      await waitFor(() => expect(screen.getByRole("heading", { name: "Changes" })).toHaveFocus());
      // The note is back on the board, and the later one did not move.
      expect(screen.getByText("2 yours")).toBeVisible();
      expect(screen.getByText("2 learned")).toBeVisible();
    });

    it("Should show why a change has no Undo", async () => {
      seedAgentMemoryMock(MEMORY);
      seedAgentMemoryChangesMock(
        memoryChangeFixture({
          id: "changed",
          kind: "edit",
          before: ["Use npm."],
          after: ["Use pnpm."],
          can_undo: false,
          undo_reason: "memory_changed_again",
        }),
        { ...deleted, can_undo: false, undo_reason: "agent_memory_budget_exceeded" }
      );
      renderEditor(<AgentMemoryEditor {...props()} />);
      await screen.findByRole("list", { name: "Memory changes" });
      expect(within(changeOf("Note changed")).getByText(/these notes changed later/)).toBeVisible();
      expect(
        within(changeOf("Note deleted")).getByText(/the memory has no room for these notes/)
      ).toBeVisible();
      expect(screen.queryByRole("button", { name: /^Undo/ })).toBeNull();
    });

    it("Should give the reason and reread the list when the daemon refuses the undo", async () => {
      seedAgentMemoryMock(MEMORY);
      seedAgentMemoryChangesMock(deleted);
      const failure = vi.spyOn(toast, "error");
      const user = userEvent.setup();
      renderEditor(<AgentMemoryEditor {...props()} />);
      const undo = await screen.findByRole("button", { name: "Undo: Note deleted" });
      // The agent changed the same note after this page read the list.
      seedAgentMemoryChangesMock({
        ...deleted,
        can_undo: false,
        undo_reason: "memory_changed_again",
      });
      await user.click(undo);
      await waitFor(() =>
        expect(failure).toHaveBeenCalledWith("Couldn't undo this change", {
          description: expect.stringContaining("these notes changed later"),
        })
      );
      expect(
        await within(changeOf("Note deleted")).findByText(/these notes changed later/)
      ).toBeVisible();
      expect(screen.queryByRole("button", { name: "Undo: Note deleted" })).toBeNull();
      failure.mockRestore();
    });

    it("Should explain joined notes once and link each of their two sources", async () => {
      const joined = {
        ...learned,
        sources: [
          { session_id: "session-learned", turn_id: "turn-learned" },
          { session_id: "session-second", turn_id: "turn-second" },
        ],
      };
      const repeated = "- 2026-10-30 · Global · Use pnpm in this project";
      server.use(
        http.get("*/api/agents/:name/memory", () => HttpResponse.json(documentFor([joined])))
      );
      seedAgentMemoryChangesMock(
        memoryChangeFixture({
          id: "joined",
          author: "daemon",
          kind: "merge",
          before: [repeated],
          archive_after: [repeated],
        })
      );
      const user = userEvent.setup();
      renderEditor(<AgentMemoryEditor {...props()} />);
      await user.click(await screen.findByRole("button", { name: "2 sources" }));
      expect(screen.getByRole("link", { name: "Original message 1" })).toHaveAttribute(
        "href",
        expect.stringContaining("session-learned?turn=turn-learned")
      );
      expect(screen.getByRole("link", { name: "Original message 2" })).toHaveAttribute(
        "href",
        expect.stringContaining("session-second?turn=turn-second")
      );

      await screen.findByRole("list", { name: "Memory changes" });
      const row = within(changeOf("Repeated notes joined"));
      expect(row.getByText(/CompozyOS/)).toBeVisible();
      expect(row.getByText("Moved to the archive")).toBeVisible();
      expect(row.getAllByText("Use pnpm in this project")).toHaveLength(1);
      expect(row.getByText(/Undo brings the archived notes back/)).toBeVisible();
    });

    it("Should say that no change exists, and let the person retry a failed read", async () => {
      seedAgentMemoryMock(MEMORY);
      let broken = true;
      server.use(
        http.get("*/api/agents/:name/memory/changes", () =>
          broken ? HttpResponse.json({ error: "busy" }, { status: 500 }) : undefined
        )
      );
      const user = userEvent.setup();
      renderEditor(<AgentMemoryEditor {...props()} />);
      const failed = await screen.findByText("Couldn't load the changes");
      // The notes stay usable without the list.
      expect(screen.getByText("Prefer short status updates.")).toBeVisible();
      broken = false;
      await user.click(
        within(failed.closest<HTMLElement>('[role="alert"]')!).getByRole("button", {
          name: "Try again",
        })
      );
      expect(
        await screen.findByText("No changes yet. Each new change appears here.")
      ).toBeVisible();
    });

    it("Should wait for the edits on screen before an undo", async () => {
      seedAgentMemoryMock(MEMORY);
      seedAgentMemoryChangesMock(deleted);
      const user = userEvent.setup();
      renderEditor(<AgentMemoryEditor {...props()} />);
      expect(await screen.findByRole("button", { name: "Undo: Note deleted" })).toBeEnabled();
      await user.click(screen.getAllByRole("button", { name: "Remove note" })[0]!);
      expect(screen.getByRole("button", { name: "Undo: Note deleted" })).toBeDisabled();
      expect(
        screen.getByText("Save or discard your edits before you undo a change.")
      ).toBeVisible();
    });
  });
});

describe("Permissions", () => {
  const alwaysOn: AgentPayload = { ...agent, kind: "always_on", provider: "claude" };

  function serveAgent(served: AgentPayload, onPut?: (body: unknown) => void) {
    server.use(
      http.get("*/api/agents/:name", () => HttpResponse.json({ agent: served })),
      http.put("*/api/agents/:name", async ({ request }) => {
        const body = (await request.json()) as { agent: Partial<AgentPayload> };
        onPut?.(body);
        return HttpResponse.json({ agent: { ...served, ...body.agent } });
      })
    );
  }

  function serveProvider(provider: string, reviewerMode?: string) {
    server.use(
      http.get("*/api/providers", () =>
        HttpResponse.json({
          providers: [
            {
              name: provider,
              display_name: provider === "codex" ? "Codex" : "Claude Code",
              default: true,
              auth_status: { state: "ok" },
              ...(reviewerMode === undefined ? {} : { reviewer_mode: reviewerMode }),
            },
          ],
        })
      )
    );
  }

  it("Should translate the upgrade offer and keep a fixed level read-only", async () => {
    serveAgent(alwaysOn);
    const view = renderEditor(
      <LocaleProvider locale="pt-BR">
        <AgentPermissionsEditor {...props({ agent: alwaysOn })} />
      </LocaleProvider>
    );
    expect(await screen.findByRole("button", { name: "Usar revisão automática" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Agora não" })).toBeVisible();
    view.unmount();
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn, readOnly: true })} />);
    expect(await screen.findByTestId("agent-permissions-level-approve-edits")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.queryByRole("button", { name: "Use Auto-review" })).toBeNull();
  });

  it("Should keep the automatic reviewer independent of the provider reviewer", async () => {
    const reviewer = { ...alwaysOn, permissions: "auto" } satisfies AgentPayload;
    serveAgent(reviewer);
    serveProvider("claude", "");
    renderEditor(<AgentPermissionsEditor {...props({ agent: reviewer })} />);
    const card = await screen.findByTestId("agent-permissions-level-auto");
    expect(card).toHaveTextContent("Runs routine work after an automatic review");
    expect(card).not.toHaveTextContent("Not available");
    expect(screen.queryByRole("button", { name: "Use Auto-review" })).toBeNull();
  });

  it("Should offer Auto-review once per existing agent without changing its definition on dismissal", async () => {
    const user = userEvent.setup();
    const put = vi.fn();
    const first = {
      ...alwaysOn,
      name: "dismiss-review",
      permissions: "approve-edits",
    } satisfies AgentPayload;
    serveAgent(first, put);
    const renderFirst = () => renderEditor(<AgentPermissionsEditor {...props({ agent: first })} />);
    const initial = renderFirst();
    await user.click(await screen.findByRole("button", { name: "Not now" }));
    expect(screen.queryByText("Fewer questions, same safety rules.")).toBeNull();
    initial.unmount();
    const reopened = renderFirst();
    await screen.findByTestId("agent-permissions-level-approve-edits");
    expect(screen.queryByRole("button", { name: "Use Auto-review" })).toBeNull();
    reopened.unmount();
    serveAgent(alwaysOn, put);
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    const accept = await screen.findByRole("button", { name: "Use Auto-review" });
    expect(put).not.toHaveBeenCalled();
    await user.click(accept);
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect(put.mock.calls[0]![0]).toMatchObject({ agent: { permissions: "auto" } });
  });

  it.each([
    { enabled: false, diagnostics: [] },
    { enabled: true, diagnostics: [{ code: "provider_disabled", message: "Provider disabled" }] },
  ])("Should keep Auto-review selectable when the daemon has no model ($enabled)", async role => {
    const user = userEvent.setup();
    serveAgent(alwaysOn);
    serveProvider("claude", "auto");
    const requested = vi.fn();
    server.use(
      http.get("*/api/roles", ({ request }) => {
        requested(new URL(request.url).searchParams.get("workspace"));
        return HttpResponse.json({ roles: [{ role: "action_review", ...role }] });
      })
    );
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn, workspace: "ws_alpha" })} />);
    const auto = await screen.findByTestId("agent-permissions-level-auto");
    await waitFor(() =>
      expect(auto).toHaveTextContent(
        "No model can review now. All these actions will wait for you."
      )
    );
    expect(requested).toHaveBeenCalledWith("ws_alpha");
    await user.click(auto);
    expect(auto).toHaveAttribute("aria-checked", "true");
    expect(screen.queryByTestId("agent-permissions-no-reviewer")).toBeNull();
  });

  it("Should show five levels with unset as the always-on default, and no Follow Settings", async () => {
    serveAgent(alwaysOn);
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    const levels = await screen.findByRole("radiogroup", { name: "Permission level" });
    const cards = levels.querySelectorAll('[role="radio"]');
    expect(Array.from(cards, card => card.textContent)).toEqual([
      expect.stringContaining("Ask before every action"),
      expect.stringContaining("Ask before changes"),
      expect.stringContaining("Accept edits"),
      expect.stringContaining("Auto-review"),
      expect.stringContaining("Full access"),
    ]);
    const edits = screen.getByTestId("agent-permissions-level-approve-edits");
    expect(edits).toHaveAttribute("aria-checked", "true");
    expect(edits).toHaveTextContent("Default");
    expect(edits).toHaveTextContent("Edits files, reads the web and runs inspection commands.");
    expect(edits).toHaveTextContent("Other commands, deletions and settings changes still ask.");
    expect(screen.queryByText("Follow Settings")).toBeNull();
    expect(screen.getByRole("radiogroup", { name: "Approval reach" })).toBeTruthy();
  });

  it.each([
    ["approve-edits", "Uses your Settings. Right now: Accept edits."],
    ["approve-all", "Uses your Settings. Right now: Full access."],
  ])(
    "Should let an on-demand agent follow Settings at %s and name the current level",
    async (mode, text) => {
      const onDemand: AgentPayload = { ...agent, kind: "on_demand", permissions: undefined };
      serveAgent(onDemand);
      server.use(
        http.get("*/api/settings/general", () =>
          HttpResponse.json({ config: { permissions: { mode } } })
        )
      );
      renderEditor(<AgentPermissionsEditor {...props({ agent: onDemand })} />);
      const follow = await screen.findByTestId("agent-permissions-level-settings");
      expect(follow).toHaveAttribute("aria-checked", "true");
      await waitFor(() => expect(follow).toHaveTextContent(text));
      expect(screen.queryByRole("radiogroup", { name: "Approval reach" })).toBeNull();
    }
  );

  // Invariant (BR-7): each screen that shows a level says when the wider-access grant changes it.
  it("Should say that wider access changes a lower level, and not Full access", async () => {
    const user = userEvent.setup();
    const wider: AgentPayload = {
      ...alwaysOn,
      permissions: "approve-edits",
      workspace_access: "unrestricted",
    };
    serveAgent(wider);
    renderEditor(<AgentPermissionsEditor {...props({ agent: wider })} />);
    const edits = await screen.findByTestId("agent-permissions-level-approve-edits");
    expect(edits).toHaveTextContent("Wider access is on");

    const full = screen.getByTestId("agent-permissions-level-approve-all");
    await user.click(full);
    expect(full).toHaveTextContent("Works in every project");
    expect(full).not.toHaveTextContent("Wider access is on");
  });

  it("Should offer the access field only below Full access, and keep the stored grant", () => {
    const onPatch = vi.fn();
    const section = (permissions: string | undefined, defaultLevel?: string) => (
      <AgentSettingsAccessSection
        defaultLevel={defaultLevel}
        disabled={false}
        draft={buildSettingsDraftFromAgent({
          ...agent,
          permissions,
          workspace_access: "unrestricted",
        })}
        onPatch={onPatch}
        readOnly={false}
      />
    );
    const { rerender } = render(section("approve-edits"));
    expect(screen.getByTestId("agent-settings-workspace-access")).toBeInTheDocument();
    expect(screen.getByTestId("agent-settings-workspace-access-reach")).toHaveTextContent(
      "Wider access is on"
    );

    // Its own level, and the Settings level that it follows.
    for (const full of [section("approve-all"), section(undefined, "approve-all")]) {
      rerender(full);
      expect(screen.queryByTestId("agent-settings-workspace-access")).toBeNull();
      expect(screen.getByTestId("agent-settings-workspace-access-reach")).toHaveTextContent(
        "Works in every project"
      );
    }
    expect(onPatch).not.toHaveBeenCalled();
  });

  it("Should use daemon review for an on-demand agent without a provider reviewer", async () => {
    const user = userEvent.setup();
    const onDemand = { ...alwaysOn, kind: "on_demand" } satisfies AgentPayload;
    serveAgent(onDemand);
    serveProvider("claude", "");
    renderEditor(<AgentPermissionsEditor {...props({ agent: onDemand })} />);
    const auto = await screen.findByTestId("agent-permissions-level-auto");
    await user.click(auto);
    expect(auto).toHaveTextContent("Runs routine work after an automatic review");
    expect(auto).toHaveTextContent("If no model can review, you decide.");
    expect(auto).not.toHaveTextContent("Not available");
  });

  it("Should explain a disabled review role for an on-demand agent saved at Auto-review", async () => {
    const reviewer: AgentPayload = { ...alwaysOn, kind: "on_demand", permissions: "auto" };
    serveAgent(reviewer);
    serveProvider("claude", "");
    server.use(
      http.get("*/api/roles", () =>
        HttpResponse.json({ roles: [{ role: "action_review", enabled: false, diagnostics: [] }] })
      )
    );
    renderEditor(<AgentPermissionsEditor {...props({ agent: reviewer })} />);
    const auto = await screen.findByTestId("agent-permissions-level-auto");
    await waitFor(() =>
      expect(auto).toHaveTextContent(
        "No model can review now. All these actions will wait for you."
      )
    );
    expect(auto).toHaveAttribute("aria-checked", "true");
  });

  it("Should not warn about the reviewer when an older daemon sends no reviewer_mode", async () => {
    const user = userEvent.setup();
    serveAgent({ ...alwaysOn, permissions: "approve-reads" });
    serveProvider("claude");
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    await user.click(await screen.findByTestId("agent-permissions-level-auto"));
    expect(screen.queryByTestId("agent-permissions-no-reviewer")).toBeNull();
  });

  it("Should list exceptions with the coverage note and block a path outside the project", async () => {
    const user = userEvent.setup();
    const put = vi.fn();
    const withRules: AgentPayload = {
      ...alwaysOn,
      permission_rules: [
        { kind: "edit", path: "docs/**", decision: "allow" },
        { kind: "delete", decision: "deny" },
      ],
    };
    serveAgent(withRules, put);
    renderEditor(<AgentPermissionsEditor {...props({ agent: withRules })} />);
    expect(await screen.findAllByTestId("agent-permission-rule")).toHaveLength(2);
    expect(screen.getByTestId("agent-permission-rules-coverage")).toHaveTextContent(
      "They can't see inside commands"
    );
    await user.click(screen.getByRole("button", { name: "Add an exception" }));
    const paths = screen.getAllByRole("textbox", { name: "Folder or file" });
    fireEvent.change(paths[2]!, { target: { value: "../secrets" } });
    expect(await screen.findByText("Fix the exception first")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(put).not.toHaveBeenCalled();
  });

  it("Should save the level, exceptions and approval reach with the definition", async () => {
    const user = userEvent.setup();
    const put = vi.fn();
    serveAgent(alwaysOn, put);
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    expect(screen.queryByTestId("agent-permission-rules-coverage")).toBeNull();
    await user.click(await screen.findByRole("radio", { name: /Full access/ }));
    await user.click(screen.getByTestId("agent-permissions-reach-workspace"));
    await user.click(screen.getByRole("button", { name: "Add an exception" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Folder or file" }), {
      target: { value: "infra/**" },
    });
    expect(screen.getByText("3 unsaved changes")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect(put.mock.calls[0]![0]).toMatchObject({
      agent: {
        permissions: "approve-all",
        session_approval: "workspace",
        permission_rules: [{ kind: "edit", path: "infra/**", decision: "allow" }],
      },
    });
  });

  it("Should say the reviewer fell back only for a running on-demand session", async () => {
    const reviewer: AgentPayload = { ...alwaysOn, kind: "on_demand", permissions: "auto" };
    serveAgent(reviewer);
    serveProvider("claude", "auto");
    const serveSessions = (state: string) =>
      server.use(
        http.get("*/api/sessions", () =>
          HttpResponse.json({
            sessions: [
              {
                ...primarySessionFixture,
                agent_name: agent.name,
                state,
                permission_mode_degraded: true,
              },
            ],
            page: { has_more: false, limit: 50, total: 1 },
          })
        )
      );
    serveSessions("stopped");
    const view = renderEditor(<AgentPermissionsEditor {...props({ agent: reviewer })} />);
    await screen.findByTestId("agent-permissions-level-auto");
    await waitFor(() => expect(screen.queryByTestId("agent-permissions-degraded")).toBeNull());
    view.unmount();

    serveSessions("active");
    renderEditor(<AgentPermissionsEditor {...props({ agent: reviewer })} />);
    expect(await screen.findByText("The reviewer isn't available right now")).toBeTruthy();
  });

  it("Should treat picking the default reach as no change, and round-trip a wider one", async () => {
    const user = userEvent.setup();
    const put = vi.fn();
    serveAgent(alwaysOn, put);
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    const children = await screen.findByTestId("agent-permissions-reach-children");
    expect(children).toHaveAttribute("aria-checked", "true");
    await user.click(children);
    expect(screen.queryByText(/unsaved change/u)).toBeNull();

    await user.click(screen.getByTestId("agent-permissions-reach-workspace"));
    await user.click(screen.getByTestId("agent-permissions-reach-children"));
    expect(screen.queryByText(/unsaved change/u)).toBeNull();

    await user.click(screen.getByTestId("agent-permissions-reach-workspace"));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1));
    expect(put.mock.calls[0]![0]).toMatchObject({ agent: { session_approval: "workspace" } });
  });

  it("Should move between levels with the arrow keys from one tab stop", async () => {
    const user = userEvent.setup();
    serveAgent(alwaysOn);
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    const edits = await screen.findByTestId("agent-permissions-level-approve-edits");
    const levels = screen.getByRole("radiogroup", { name: "Permission level" });
    expect(levels.querySelectorAll('[role="radio"][tabindex="0"]')).toHaveLength(1);
    edits.focus();
    await user.keyboard("{ArrowDown}");
    const auto = screen.getByTestId("agent-permissions-level-auto");
    expect(auto).toHaveAttribute("aria-checked", "true");
    expect(auto).toHaveFocus();
  });

  it("Should follow the daemon's path rule, check glob syntax and tie the message to its row", async () => {
    const user = userEvent.setup();
    serveAgent(alwaysOn);
    renderEditor(<AgentPermissionsEditor {...props({ agent: alwaysOn })} />);
    await user.click(await screen.findByRole("button", { name: "Add an exception" }));
    const path = screen.getByRole("textbox", { name: "Folder or file" });
    fireEvent.change(path, { target: { value: "docs/../src/**" } });
    expect(path).not.toHaveAttribute("aria-invalid");
    fireEvent.change(path, { target: { value: "docs/[" } });
    const message = await screen.findByText(/Close every \[ and \{/u);
    expect(path).toHaveAttribute("aria-describedby", message.id);
    fireEvent.change(path, { target: { value: "docs/../../secrets" } });
    expect(await screen.findByText(/Use a path inside the project/u)).toBeTruthy();
  });

  it("Should be read-only for an extension-owned agent", async () => {
    const owned: AgentPayload = { ...alwaysOn, package_owned: true };
    serveAgent(owned);
    renderEditor(<AgentPermissionsEditor {...props({ agent: owned, readOnly: true })} />);
    expect(await screen.findByTestId("agent-read-only-notice")).toHaveTextContent(
      "Duplicate the agent to make changes."
    );
    expect(screen.getByTestId("agent-permissions-level-deny-all")).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Add an exception" })).toBeNull();
  });

  it("Should declutter permission prose into HelpTips, show only the selected mode summary, and never nest HelpTip inside label", async () => {
    const withRule: AgentPayload = {
      ...alwaysOn,
      permission_rules: [{ kind: "edit", path: "docs/**", decision: "allow" }],
    };
    serveAgent(withRule);
    const { container } = renderEditor(<AgentPermissionsEditor {...props({ agent: withRule })} />);

    expect(
      await screen.findByRole("button", { name: "About what can it do on its own" })
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "About whose requests can it answer" })
    ).toBeVisible();
    expect(screen.getByRole("button", { name: "About exceptions" })).toBeVisible();
    expect(screen.getByRole("button", { name: "About path patterns" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "About exception precedence" })).toBeInTheDocument();
    expect(
      screen.queryByText(/It can edit files, so it can also change its own definition\./)
    ).toBeNull();
    expect(screen.queryByText(/Child sessions don't inherit any of this\./)).toBeNull();
    // Unselected permission levels omit permanent description prose; selected mode keeps its summary.
    expect(screen.getByTestId("agent-permissions-level-approve-edits")).toHaveTextContent(
      /Edits files/i
    );
    expect(screen.getByTestId("agent-permissions-level-deny-all")).toHaveTextContent(
      /^Ask before every action$/
    );
    expect(container.querySelectorAll('label [data-slot="help-tip"]')).toHaveLength(0);
  });
});
