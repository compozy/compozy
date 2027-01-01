import { HttpResponse, type HttpHandler } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import type { RestartImpact, ScheduledRestart } from "@/systems/settings";

import { restartImpactFixture, scheduledRestartFixture } from "./restart-fixtures";

export interface RestartMockState {
  impact?: RestartImpact;
  schedule?: ScheduledRestart | null;
}

/** The restart routes over one state, so a schedule or an answer shows in the next read. */
export function restartHandlers(initial: RestartMockState = {}): HttpHandler[] {
  const impact = initial.impact ?? restartImpactFixture;
  let schedule = initial.schedule ?? null;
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
  ];
}
