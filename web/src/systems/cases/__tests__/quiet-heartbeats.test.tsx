/** Owner: the quiet heartbeats screen. It shows what the grouped read says, and opens its rows. */
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from "vitest";

import { handlers as profileHandlers } from "@/systems/profiles/mocks";

import { quietGroupFixture, quietReadFixture } from "../mocks/case-fixtures";
import type { QuietRead } from "../types";
import { renderCases } from "./render-cases";

const server = setupServer(...profileHandlers);
const reads: URLSearchParams[] = [];
const rowReads: URLSearchParams[] = [];
let answer: () => QuietRead = () => quietReadFixture();
const initialLocale = getLocalePreference();

const checkIn = (id: string, at: string, called = false) => ({
  id,
  created_at: at,
  called_model: called,
  quiet_reason: called ? "" : "source_failed",
  evidence: "recorded",
  sources: [],
});

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
beforeEach(() => {
  reads.length = 0;
  rowReads.length = 0;
  server.use(
    http.get("*/api/agent-instances/quiet-check-ins", ({ request }) => {
      reads.push(new URL(request.url).searchParams);
      return HttpResponse.json(answer());
    }),
    http.get("*/api/agent-instances/:id/check-ins", ({ request }) => {
      const query = new URL(request.url).searchParams;
      rowReads.push(query);
      return HttpResponse.json(
        query.get("cursor")
          ? { check_ins: [checkIn("c1", "2026-03-10T09:00:00Z", true)], next_cursor: "" }
          : { check_ins: [checkIn("c2", "2026-03-10T11:00:00Z")], next_cursor: "c2" }
      );
    })
  );
});
afterEach(async () => {
  answer = () => quietReadFixture();
  server.resetHandlers();
  await act(() => setLocalePreference(initialLocale));
});

const warning = () => screen.findByText("1 source couldn't be checked");

describe("quiet heartbeats", () => {
  it("Should set the failed source apart and put its group first, with the daemon counts", async () => {
    await renderCases("/quiet-heartbeats");

    expect(await warning()).toBeInTheDocument();
    expect(screen.getByText("5 of 6 recorded heartbeats called no model.")).toBeInTheDocument();
    expect(screen.queryByText(/all quiet/i)).not.toBeInTheDocument();
    const [first, second] = within(screen.getByRole("region", { name: /triage/i })).getAllByRole(
      "button"
    );
    expect(first).toHaveTextContent("Source failed");
    expect(first).toHaveTextContent("alarms couldn't be checked");
    expect(first).toHaveTextContent("2 heartbeats");
    expect(second).toHaveTextContent("Nothing found");
    expect(second).toHaveTextContent("3 heartbeats");
  });

  it("Should keep the warning when the only failure called a model and has no group", async () => {
    answer = () => quietReadFixture({ groups: [quietGroupFixture()] });
    const user = userEvent.setup();
    await renderCases("/quiet-heartbeats");

    await warning();
    expect(screen.queryByText("Source failed")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Failed sources" }));
    await user.click(screen.getByRole("button", { name: /alarms/ }));
    await screen.findByRole("group", { name: "Times of these heartbeats" });
    expect(screen.getByText(/1 of 3 heartbeats called a model/)).toBeInTheDocument();
    expect(rowReads[0]?.get("failed_source")).toBe("alarms");
    expect(rowReads[0]?.get("since")).toBe(reads[0]?.get("since"));
  });

  it("Should open a group with its own filters and page to the rest", async () => {
    const user = userEvent.setup();
    await renderCases("/quiet-heartbeats?period=7d");

    await user.click(await screen.findByRole("button", { name: /Nothing found/ }));
    await user.click(await screen.findByRole("button", { name: "Show 2 more" }));

    expect(await screen.findByText("This heartbeat called a model")).toBeInTheDocument();
    expect(Object.fromEntries(rowReads[0] ?? [])).toMatchObject({
      quiet_reason: "nothing_found",
      evidence: "recorded",
      since: reads[0]?.get("since"),
      until: "2026-03-10T11:00:00.001Z",
    });
    expect(rowReads[1]?.get("cursor")).toBe("c2");
    expect(screen.getByRole("group", { name: "Times of these heartbeats" })).toHaveFocus();
  });

  it("Should open the sources of a failed group in the profile of its agent", async () => {
    answer = () =>
      quietReadFixture({
        agents: [
          {
            agent_instance_id: "inst-1",
            agent_name: "triage",
            workspace_id: "ws-1",
            profile_name: "client",
            state: "active",
            checks_enabled: true,
          },
        ],
        groups: [quietGroupFixture({ reason: "source_failed" })],
      });
    const user = userEvent.setup();
    await renderCases("/quiet-heartbeats");

    await user.click(await screen.findByRole("button", { name: /source failed/i }));
    expect(await screen.findByRole("link", { name: "Open Heartbeat sources" })).toHaveAttribute(
      "href",
      "/agents/triage/check-ins?workspace=ws-1&profile=client"
    );
  });

  it("Should say what is not recorded and how each agent stands now", async () => {
    answer = () =>
      quietReadFixture({
        agents: [
          {
            agent_instance_id: "inst-1",
            agent_name: "triage",
            workspace_id: "",
            profile_name: "default",
            state: "paused",
            checks_enabled: true,
          },
          {
            agent_instance_id: "inst-2",
            agent_name: "review",
            workspace_id: "",
            profile_name: "default",
            state: "active",
            checks_enabled: false,
          },
        ],
        groups: [quietGroupFixture({ evidence: "unknown" })],
        source_failures: [],
      });
    await renderCases("/quiet-heartbeats");

    expect(await screen.findByText("Source results not recorded")).toBeInTheDocument();
    expect(screen.queryByText("Nothing found")).not.toBeInTheDocument();
    expect(screen.getByText(/is paused now/)).toBeInTheDocument();
    expect(screen.getByText(/Heartbeat is off for/)).toBeInTheDocument();
  });

  it("Should keep the period and the filters in the address", async () => {
    const user = userEvent.setup();
    const { router } = await renderCases("/quiet-heartbeats?instance=inst-1&reason=nothing_found");

    await warning();
    expect(reads[0]?.get("instance")).toBe("inst-1");
    expect(reads[0]?.get("reason")).toBe("nothing_found");
    await user.click(screen.getByRole("button", { name: "Last 24 hours" }));
    await waitFor(() => expect(router.state.location.search).toMatchObject({ period: "24h" }));
    await user.click(screen.getByRole("button", { name: "Clear filters" }));
    await waitFor(() => expect(router.state.location.search).toEqual({ period: "24h" }));
  });

  it("Should show an empty screen only when nothing was ever recorded", async () => {
    answer = () =>
      quietReadFixture({
        agents: [],
        groups: [],
        source_failures: [],
        history_from: "",
        recorded_total: 0,
        called_model_total: 0,
      });
    await renderCases("/quiet-heartbeats");

    expect(await screen.findByText("No heartbeat recorded yet")).toBeInTheDocument();
  });

  it("Should say from when history exists, instead of showing zero", async () => {
    answer = () => quietReadFixture({ history_from: new Date().toISOString() });
    await renderCases("/quiet-heartbeats?period=7d");

    expect(await screen.findByText(/History starts on/)).toBeInTheDocument();
  });

  it("Should offer to read again after an error, without saying that all was quiet", async () => {
    let failing = true;
    server.use(
      http.get("*/api/agent-instances/quiet-check-ins", () =>
        failing
          ? HttpResponse.json({ error: "boom" }, { status: 500 })
          : HttpResponse.json(quietReadFixture())
      )
    );
    const user = userEvent.setup();
    await renderCases("/quiet-heartbeats");

    expect(await screen.findByText("Couldn't load the heartbeats.")).toBeInTheDocument();
    failing = false;
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(await warning()).toBeInTheDocument();
  });

  it("Should speak Portuguese", async () => {
    await act(() => setLocalePreference("pt-BR"));
    await renderCases("/quiet-heartbeats");

    expect(await screen.findByText("Não foi possível verificar 1 origem")).toBeInTheDocument();
    expect(screen.getByText("Origem falhou")).toBeInTheDocument();
    expect(screen.getByText("3 heartbeats")).toBeInTheDocument();
  });
});
