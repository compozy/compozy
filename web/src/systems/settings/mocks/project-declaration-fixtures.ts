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

export const changedProjectCommand = {
  digest: "build-v2",
  details: [{ field: "command", value: "bun run check" }],
};

export function projectDeclarationFixtures(state: string) {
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
  if (state === "changed") Object.assign(hook, changedProjectCommand);
  const items: ProjectDeclaration[] =
    state === "empty" || state === "loading" || state === "error"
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
  return items;
}
