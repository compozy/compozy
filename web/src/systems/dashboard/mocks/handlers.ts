import { HttpResponse, type HttpHandler } from "msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { automationSuggestionFixtures } from "@/systems/automation/mocks";

import { activityEntriesFixture, activityRollupFixture } from "./activity-fixtures";
import {
  homeActivityFixture,
  homeFinishedSessionsSummaryFixture,
  homeLoopAttentionNodesFixture,
  homeLoopExecutionsSummaryFixture,
  homeOverviewFixture,
} from "./fixtures";
import {
  FIRST_TASK_RESULT,
  firstProjectTaskFixtures,
  firstTextTaskFixtures,
  makeFirstTaskCatalog,
  makeFirstTaskRun,
} from "./first-task-fixtures";

const RUN_PREFIX = "first-run-";

/** The run ID names its task, so these handlers keep no state. */
function firstTaskRunOf(id: string, state: string) {
  const taskId = id.slice(RUN_PREFIX.length);
  const option = [...firstProjectTaskFixtures, ...firstTextTaskFixtures].find(
    task => task.id === taskId
  );
  return makeFirstTaskRun({
    id,
    task_id: taskId,
    reads: option?.input === "none" ? option.reads : [],
    state,
    ...(state === "done" ? { result: FIRST_TASK_RESULT } : {}),
  });
}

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
  compozyApiMock.get("/api/first-tasks", ({ request }) => {
    const workspace = new URL(request.url).searchParams.get("workspace") ?? "";
    return HttpResponse.json(
      makeFirstTaskCatalog({
        workspace,
        ...(workspace === "@user" ? { tasks: firstTextTaskFixtures } : {}),
      })
    );
  }),
  compozyApiMock.post("/api/first-tasks/runs", async ({ request }) => {
    const { task_id } = await request.json();
    return HttpResponse.json(firstTaskRunOf(`${RUN_PREFIX}${task_id}`, "running"), { status: 202 });
  }),
  compozyApiMock.get("/api/first-tasks/runs/{id}", ({ params }) =>
    HttpResponse.json(firstTaskRunOf(String(params.id), "done"))
  ),
  compozyApiMock.post("/api/first-tasks/runs/{id}/cancel", ({ params }) =>
    HttpResponse.json(firstTaskRunOf(String(params.id), "canceled"))
  ),
  compozyApiMock.post("/api/first-tasks/runs/{id}/routine", () =>
    HttpResponse.json({ suggestion: automationSuggestionFixtures[0] })
  ),
];
