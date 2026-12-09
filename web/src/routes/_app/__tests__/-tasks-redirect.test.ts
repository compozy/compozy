// Suite: Legacy Tasks route redirects (S1)
// Invariant: /tasks and any /tasks/* subpath replace-navigate to /sessions without a history entry.
// Boundary IN: the tasks and tasks/$ route beforeLoad handlers.
// Boundary OUT: TanStack Router navigation runtime.
import { isRedirect } from "@tanstack/react-router";
import { describe, expect, it } from "vitest";

import { Route as TasksRoute } from "../tasks";
import { Route as TasksSplatRoute } from "../tasks.$";

type BeforeLoad = (args: {
  location: { pathname: string; search: Record<string, unknown> };
  search: Record<string, unknown>;
}) => unknown;

function redirectOf(route: { options: { beforeLoad?: unknown } }, pathname: string, search = {}) {
  try {
    (route.options.beforeLoad as BeforeLoad)({ location: { pathname, search }, search });
  } catch (error) {
    if (isRedirect(error)) return error.options;
    throw error;
  }
  throw new Error(`Expected ${pathname} to redirect`);
}

describe("legacy tasks route redirects", () => {
  it("Should replace-redirect /tasks and legacy search params to /sessions", () => {
    expect(redirectOf(TasksRoute, "/tasks")).toMatchObject({
      to: "/sessions",
      replace: true,
    });
    expect(redirectOf(TasksRoute, "/tasks", { mode: "kanban", status: "ready" })).toMatchObject({
      to: "/sessions",
      replace: true,
    });
  });

  it("Should replace-redirect any /tasks/* subpath to /sessions", () => {
    expect(redirectOf(TasksSplatRoute, "/tasks/new")).toMatchObject({
      to: "/sessions",
      replace: true,
    });
    expect(redirectOf(TasksSplatRoute, "/tasks/task-1")).toMatchObject({
      to: "/sessions",
      replace: true,
    });
    expect(redirectOf(TasksSplatRoute, "/tasks/task-1/runs/run-1")).toMatchObject({
      to: "/sessions",
      replace: true,
    });
  });
});
