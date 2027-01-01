import { HttpResponse, type HttpHandler } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import type { RestartImpact, ScheduledRestart } from "@/systems/settings";
import type { RestartContinueResult, RestartReport } from "@/systems/settings/types";

import { restartImpactFixture, scheduledRestartFixture } from "./restart-fixtures";

export interface RestartMockState {
  impact?: RestartImpact;
  schedule?: ScheduledRestart | null;
  /** The reports that the daemon keeps, newest first. None by default. */
  reports?: RestartReport[];
  /** The turns that do not start, by their interruption. The others continue. */
  refused?: Readonly<Record<string, string>>;
}

/** The restart routes over one state, so a schedule or an answer shows in the next read. */
export function restartHandlers(initial: RestartMockState = {}): HttpHandler[] {
  const impact = initial.impact ?? restartImpactFixture;
  let schedule = initial.schedule ?? null;
  const reports = initial.reports ?? [];
  const body = () => ({ scheduled_restart: schedule });
  return [
    compozyApiMock.get("/api/daemon/restart-impact", () => HttpResponse.json(impact)),
    compozyApiMock.get("/api/daemon/scheduled-restarts", () => HttpResponse.json(body())),
    compozyApiMock.get("/api/daemon/scheduled-restarts/{id}", () => HttpResponse.json(body())),
    compozyApiMock.post("/api/daemon/scheduled-restarts", async ({ request }) => {
      const input = await request.json();
      schedule = { ...scheduledRestartFixture, ...input, waits_for: impact.waits_for };
      return HttpResponse.json(body(), { status: 202 });
    }),
    compozyApiMock.post("/api/daemon/scheduled-restarts/{id}/answer", async ({ request }) => {
      const { answer } = await request.json();
      if (schedule) {
        schedule = {
          ...schedule,
          revision: schedule.revision + 1,
          state: answer === "cancel" ? "canceled" : "waiting",
          immediate: answer === "restart_now",
        };
      }
      return HttpResponse.json(body());
    }),
    compozyApiMock.get("/api/daemon/restarts", () => HttpResponse.json({ restarts: reports })),
    compozyApiMock.get("/api/daemon/restarts/{id}", ({ params }) => {
      const report = reports.find(({ id }) => id === params.id);
      return report
        ? HttpResponse.json(report)
        : HttpResponse.json({ error: "Restart not found" }, { status: 404 });
    }),
    compozyApiMock.post("/api/daemon/restarts/{id}/continue", ({ params }) => {
      const report = reports.find(({ id }) => id === params.id);
      const open = report?.items.filter(item => item.can_continue) ?? [];
      const results = open.map((item): RestartContinueResult => {
        const interruption = item.interruption_id ?? "";
        const reason = initial.refused?.[interruption];
        return {
          session_id: item.session_id ?? "",
          interruption_id: interruption,
          status: reason ? "refused" : "continuing",
          ...(reason ? { reason } : {}),
        };
      });
      return HttpResponse.json({ results });
    }),
  ];
}
