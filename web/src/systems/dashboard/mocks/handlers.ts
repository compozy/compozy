import { HttpResponse, type HttpHandler } from "msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import { activityEntriesFixture, activityRollupFixture } from "./activity-fixtures";
import {
  homeActivityFixture,
  homeFinishedSessionsSummaryFixture,
  homeLoopAttentionNodesFixture,
  homeLoopExecutionsSummaryFixture,
  homeOverviewFixture,
} from "./fixtures";

export const handlers: HttpHandler[] = [
  compozyApiMock.get("/api/observe/overview", () =>
    HttpResponse.json({ overview: homeOverviewFixture })
  ),
  compozyApiMock.get("/api/loop-executions/summary", () =>
    HttpResponse.json(homeLoopExecutionsSummaryFixture)
  ),
  compozyApiMock.get("/api/sessions/finished-summary", () =>
    HttpResponse.json(homeFinishedSessionsSummaryFixture)
  ),
  compozyApiMock.get("/api/loop-nodes", () => HttpResponse.json(homeLoopAttentionNodesFixture)),
  compozyApiMock.get("/api/workspaces/{workspace_id}/loop-nodes", () =>
    HttpResponse.json(homeLoopAttentionNodesFixture)
  ),
  compozyApiMock.get("/api/permissions/rollup", ({ request }) =>
    HttpResponse.json(
      activityRollupFixture(new URL(request.url).searchParams.get("unattended") === "true")
    )
  ),
  compozyApiMock.get("/api/permissions", ({ request }) =>
    HttpResponse.json({
      entries: activityEntriesFixture(
        new URL(request.url).searchParams.get("unattended") === "true"
      ),
    })
  ),
  compozyApiMock.get("/api/logs", ({ request }) => {
    const limit = Number(new URL(request.url).searchParams.get("limit"));
    const events = limit > 0 ? homeActivityFixture.slice(0, limit) : homeActivityFixture;
    return HttpResponse.json({ events, truncated: false });
  }),
];
