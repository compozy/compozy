import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import { attemptFixture, caseFixture, stepFixture } from "../mocks/case-fixtures";
import type { Case } from "../types";
import { renderCases } from "./render-cases";

vi.mock("@/systems/status/hooks/use-daemon-connection-status", () => ({
  useDaemonConnectionStatus: () => "connected",
}));

vi.mock("../adapters/case-stream", () => ({
  openCaseStream: () => () => undefined,
}));

const server = setupServer(...profileHandlers);

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  server.resetHandlers();
  act(() => setLocalePreference(preference));
});

const ORIGIN = caseFixture().steps[0]!;
const preference = getLocalePreference();

/** Triage ran, then an implementer with a failed, an unended and a live attempt. */
function lanesCase(overrides: Partial<Case> = {}): Case {
  const triage = stepFixture();
  const build = stepFixture({
    id: "step-build",
    label: "Builder",
    agent_name: "builder",
    attempts: [
      attemptFixture({
        id: "build-failed",
        step_id: "step-build",
        status: "failed",
        started_at: "2026-03-10T11:20:00Z",
        ended_at: "2026-03-10T11:30:00Z",
      }),
      attemptFixture({
        id: "build-lost",
        step_id: "step-build",
        status: "unknown",
        started_at: "2026-03-10T11:35:00Z",
        ended_at: undefined,
      }),
      attemptFixture({
        id: "build-live",
        step_id: "step-build",
        status: "running",
        started_at: "2026-03-10T11:40:00Z",
        ended_at: undefined,
      }),
    ],
    attempts_total: 5,
    status_totals: { failed: 2, unknown: 1, running: 1, completed: 1 },
    chosen_attempt_id: "build-live",
    first_started_at: "2026-03-10T11:20:00Z",
    worst_status: "failed",
  });
  return caseFixture({
    steps: [ORIGIN, triage, build],
    links: [
      {
        id: "asked",
        from: "attempt-1",
        to: "build-live",
        kind: "delegated",
        evidence: "derived",
        at: "2026-03-10T11:40:00Z",
      },
    ],
    idle: [{ from: "2026-03-10T10:20:00Z", to: "2026-03-10T11:20:00Z", complete: true }],
    ...overrides,
  });
}

async function renderLanes(data: Case = lanesCase()) {
  server.use(http.get("*/api/cases/:id", () => HttpResponse.json(data)));
  const user = userEvent.setup();
  const rendered = await renderCases("/cases/case-1?view=lanes");
  await screen.findByRole("list", { name: /Lanes of this case|Raias deste caso/ });
  const bar = (id: string) => rendered.container.querySelector(`[data-attempt="${id}"]`);
  return { ...rendered, user, bar };
}

describe("Lanes view (WT-013)", () => {
  it("Should draw a live bar to now and leave a bar with an unknown end open", async () => {
    const { user, bar } = await renderLanes();

    await user.click(screen.getByRole("button", { name: /^Builder, 5 attempts/ }));

    expect(bar("build-live")).toHaveAttribute("data-open", "true");
    expect(bar("build-lost")).toHaveAttribute("data-end-unknown", "true");
    expect(bar("build-lost")).not.toHaveAttribute("data-open");
    expect(bar("build-failed")).not.toHaveAttribute("data-end-unknown");
  });

  it("Should say what a closed lane holds, also the attempts that are not loaded", async () => {
    const { bar } = await renderLanes();

    const lane = screen.getByRole("button", { name: /^Builder, 5 attempts/ });
    expect(lane).toHaveAttribute("aria-expanded", "false");
    expect(lane).toHaveAccessibleName(/2 failed/);
    expect(lane).toHaveAccessibleName(/3 of 5 shown/);
    expect(bar("build-failed")).toHaveAttribute("data-tone", "failed");
  });

  it.each([
    { complete: true, text: "1h with no recorded work" },
    { complete: false, text: "No recorded work" },
  ])("Should name a folded stretch with complete $complete", async ({ complete, text }) => {
    await renderLanes(
      lanesCase({
        idle: [{ from: "2026-03-10T10:20:00Z", to: "2026-03-10T11:20:00Z", complete }],
      })
    );

    expect(screen.getByText(text)).toBeInTheDocument();
  });

  it("Should draw a derived link dashed and a missing one as a loose end (WT-002)", async () => {
    const { user, container } = await renderLanes();
    await user.click(screen.getByRole("button", { name: /^Builder, 5 attempts/ }));

    expect(container.querySelector('[data-arc-group="asked"]')).toHaveAttribute(
      "stroke-dasharray",
      "4 3"
    );
    expect(container.querySelector('[data-slot="lane-chart-loose-end"]')).toHaveTextContent("?");
  });

  it.each([
    { locale: "en" as const, name: /^Waited 5\s?m for you$/ },
    { locale: "pt-BR" as const, name: /^Esperou você por 5\s?min$/ },
  ])("Should mark a wait for the operator that is over in $locale", async ({ locale, name }) => {
    act(() => setLocalePreference(locale));
    const triage = stepFixture({
      attempts: [
        attemptFixture({
          waits: [
            {
              kind: "permission",
              started_at: "2026-03-10T10:05:00Z",
              ended_at: "2026-03-10T10:10:00Z",
            },
          ],
        }),
      ],
    });
    const { user, bar } = await renderLanes(lanesCase({ steps: [ORIGIN, triage], links: [] }));

    await user.click(screen.getByRole("button", { name }));

    expect(bar("attempt-1")).toHaveAttribute("aria-pressed", "true");
  });

  it("Should keep the selection across views", async () => {
    const { user, bar, router } = await renderLanes();

    await user.click(bar("build-failed") as HTMLElement);
    expect(router.state.location.search).toMatchObject({ attempt: "build-failed" });
    await user.click(screen.getByText("Path"));
    await user.click(screen.getByText("Lanes"));

    expect(bar("build-failed")).toHaveAttribute("aria-pressed", "true");
  });

  it("Should name the folded stretch in the language of the reader (WT-010)", async () => {
    act(() => setLocalePreference("pt-BR"));
    await renderLanes();

    const lanes = screen.getByRole("list", { name: "Raias deste caso" });
    expect(within(lanes).getAllByRole("listitem").length).toBeGreaterThan(0);
    expect(screen.getByText(/sem trabalho registrado/)).toBeInTheDocument();
  });
});
