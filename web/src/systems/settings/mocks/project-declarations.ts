import { getLocale } from "@compozy/i18n";
import * as shell from "@compozy/i18n/messages/shell_core";
import { delay, HttpResponse } from "msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import type { ProjectDeclaration } from "../adapters/project-declarations";

export const projectHookFixture: ProjectDeclaration = {
  id: "hook-build",
  name: "check-types",
  kind: "hook",
  state: "waiting",
  active: false,
  source: ".compozy/config.toml",
  digest: "build-v1",
  details: [
    { field: "event", value: "session.started" },
    { field: "command", value: "bun run typecheck" },
  ],
};

export function projectApprovalHandlers(
  state: "review" | "long" | "changed" | "loading" | "error" | "empty" = "review"
) {
  let changed = state === "changed";
  const hook = { ...projectHookFixture };
  if (state === "long") {
    hook.details = [
      { field: "event", value: "session.started" },
      {
        field: "command",
        value:
          "bun run ./scripts/validate-workspace.ts --config ./packages/integration/fixtures/project-permissions-review-and-approval/config.toml --token '[REDACTED]' --dry-run",
      },
    ];
  }
  const items: ProjectDeclaration[] =
    state === "empty"
      ? []
      : [
          hook,
          {
            id: "agent-review",
            kind: "agent",
            name: "reviewer",
            source: ".compozy/agents/reviewer/AGENT.md",
            digest: "agent-v1",
            state: "waiting",
            active: true,
            details: [{ field: "command", value: "claude --acp" }],
          },
          {
            id: "permissions",
            kind: "permissions",
            name: "mode",
            source: ".compozy/config.toml",
            digest: "mode-v1",
            state: "approved",
            active: true,
            details: [{ field: "mode", value: "approve-edits" }],
          },
        ];
  return [
    compozyApiMock.get("/api/settings/project-declarations", async () => {
      if (state === "loading") await delay("infinite");
      if (state === "error")
        return HttpResponse.json(
          { error: shell.shell_core_read_approvals({}, { locale: getLocale() }) },
          { status: 403 }
        );
      return HttpResponse.json({ declarations: items });
    }),
    compozyApiMock.put("/api/settings/project-declarations/{id}/approval", ({ params }) => {
      const declaration = items.find(item => item.id === params.id);
      if (!declaration)
        return HttpResponse.json({ error: "Declaration not found." }, { status: 404 });
      if (changed) {
        changed = false;
        declaration.digest = "build-v2";
        declaration.details = [{ field: "command", value: "bun run check" }];
        return HttpResponse.json(
          { error: "The declaration changed.", code: "project_declaration_changed" },
          { status: 409 }
        );
      }
      declaration.active = true;
      declaration.state = "approved";
      return HttpResponse.json({ declaration });
    }),
    compozyApiMock.delete("/api/settings/project-declarations/{id}/approval", ({ params }) => {
      const declaration = items.find(item => item.id === params.id);
      if (!declaration)
        return HttpResponse.json({ error: "Declaration not found." }, { status: 404 });
      declaration.active = declaration.kind !== "hook";
      declaration.state = "waiting";
      return HttpResponse.json({ declaration });
    }),
  ];
}
