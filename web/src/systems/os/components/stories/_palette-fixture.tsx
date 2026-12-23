import { QueryClient } from "@tanstack/react-query";
import { HttpResponse } from "msw";
import { fireEvent, fn, type within } from "storybook/test";

import { closeProfileDialog, resetProfileViews } from "@/systems/profiles";
import { createSessionCreateStore, SessionCreateProvider } from "@/systems/session";
import { sessionFixtures } from "@/systems/session/mocks";
import { rehydrateActiveWorkspaceStore, setActiveWorkspaceId } from "@/systems/workspace";
import { type worktreeListingFixture, workspaceFixtures } from "@/systems/workspace/mocks";
import { storyDefaultWorkspaceId } from "@/storybook/fintech-scenario";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import { CmdPaletteRegistryProvider } from "../../contexts/cmd-palette-registry-context";
import { OsShellContext, type OsShellHandle } from "../../contexts/os-shell-context";
import type { CmdPaletteDispatch } from "../../hooks/use-cmd-palette-dispatch";
import type { CmdPaletteContextSnapshot } from "../../lib/cmd-palette-context";
import { buildPaletteRegistry } from "../../lib/cmd-palette-registry";
import type { PaletteRegistry } from "../../lib/cmd-palette-types";
import { RoutingCoordinator, type OsRouterPort } from "../../lib/routing-coordinator";
import type { PaletteViewFrame } from "../../lib/palette-view-stack";
import {
  cmdPaletteCatalogFixture,
  cmdPaletteRankSignalsFixture,
} from "../../mocks/cmd-palette-fixtures";
import { WindowManagerRuntime } from "../../runtime/window-manager-runtime";
import { windowManagerStore } from "../../stores/window-manager-store";
import { OsCommandPalette } from "../os-command-palette";
import { DesktopShell } from "./_desktop";

type PaletteArgs = React.ComponentProps<typeof OsCommandPalette>;

export const PALETTE_SESSIONS = sessionFixtures.filter(
  session => session.workspace_id === storyDefaultWorkspaceId
);

export type SessionFixture = (typeof sessionFixtures)[number];

function shellSettings() {
  return {
    available_scopes: ["user" as const],
    config: { sessions: { sort: "last_activity" as const } },
    legacy_scope: { explicit: false, revision: 0, value: "workspace" as const },
    scope: "user" as const,
    section: "shell" as const,
    warnings: [],
  };
}

export function paletteHandlers(
  sessions: SessionFixture[],
  worktrees?: typeof worktreeListingFixture
) {
  return storybookMswParameters({
    workspace: [
      compozyApiMock.get("/api/workspaces", () =>
        HttpResponse.json({ workspaces: workspaceFixtures })
      ),
      ...(worktrees
        ? [
            compozyApiMock.get("/api/workspaces/{workspace_id}/worktrees", () =>
              HttpResponse.json(worktrees)
            ),
          ]
        : []),
    ],
    ...(worktrees
      ? {
          os: [
            compozyApiMock.get("/api/cmd-palette/rank-signals", () =>
              HttpResponse.json(cmdPaletteRankSignalsFixture)
            ),
          ],
        }
      : {}),
    settings: [compozyApiMock.get("/api/settings/shell", () => HttpResponse.json(shellSettings()))],
    session: [
      compozyApiMock.get("/api/sessions", ({ request }) => {
        const params = new URL(request.url).searchParams;
        const workspace = params.get("workspace_id")?.trim();
        const words = (params.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
        const scoped = sessions.filter(session => {
          if (words.some(word => !session.name?.toLowerCase().includes(word))) return false;
          return (
            workspace === undefined ||
            session.workspace_id === workspace ||
            session.workspace_path === workspace
          );
        });
        return HttpResponse.json({
          sessions: scoped,
          page: { has_more: false, limit: 100, total: scoped.length },
        });
      }),
    ],
  });
}

/** Seeds the shell's view path so a story can open at a given level. */
export function paletteViewLoader(stack: readonly PaletteViewFrame[]) {
  return async () => {
    windowManagerStore.trigger.paletteViewStackSet({ stack });
    return {};
  };
}

/** Each palette story starts in the default project, with no profile view and no open dialog. */
export async function resetPaletteScope() {
  await rehydrateActiveWorkspaceStore();
  setActiveWorkspaceId(storyDefaultWorkspaceId);
  resetProfileViews();
  closeProfileDialog();
  return {};
}

function createStoryShell(): OsShellHandle {
  const manager = new WindowManagerRuntime(new QueryClient());
  const router: OsRouterPort = { navigate: () => {}, replace: () => {} };
  return {
    projection: manager.projectionAtom,
    manager,
    coordinator: new RoutingCoordinator(manager, router),
  };
}

export const STORY_SHELL = createStoryShell();
export const STORY_SESSION_CREATE_STORE = createSessionCreateStore();
export const STORY_DISPATCH: CmdPaletteDispatch = {
  run: async () => ({ status: "ran" }),
  runById: async () => ({ status: "ran" }),
  executeClientOp: async () => undefined,
  setPinned: async () => undefined,
};

export const STORY_DESKTOP_CONTEXT: CmdPaletteContextSnapshot = {
  "window.focused": true,
  "window.floating": false,
  "window.stacked": false,
  "desktop.windowCount": 1,
  "scope.global": false,
  "shell.desktop": true,
  "session.focused.state": "idle",
  "workspace.trusted": true,
};

export const STORY_REGISTRY = buildPaletteRegistry({
  catalog: {
    commands: cmdPaletteCatalogFixture.commands,
    sources: cmdPaletteCatalogFixture.sources,
    catalogRevision: cmdPaletteCatalogFixture.catalog_revision,
  },
  context: STORY_DESKTOP_CONTEXT,
  daemonReachable: true,
  stale: false,
  platform: "MacIntel",
});

/** The production palette over the desktop, with the registry that a story's profile sees. */
export function PaletteStory({
  args,
  registry = STORY_REGISTRY,
}: {
  args: PaletteArgs;
  registry?: PaletteRegistry;
}) {
  return (
    <OsShellContext.Provider value={STORY_SHELL}>
      <CmdPaletteRegistryProvider registry={registry}>
        <SessionCreateProvider store={STORY_SESSION_CREATE_STORE}>
          <DesktopShell wallpaper="ember" deskHint>
            <OsCommandPalette {...args} />
          </DesktopShell>
        </SessionCreateProvider>
      </CmdPaletteRegistryProvider>
    </OsShellContext.Provider>
  );
}

export function renderPalette(args: PaletteArgs) {
  return <PaletteStory args={args} />;
}

export const OPEN_ARGS = { open: true, onOpenChange: fn(), dispatch: STORY_DISPATCH };

export async function setPaletteQuery(
  canvas: ReturnType<typeof within>,
  value: string,
  placeholder = "Search apps, sessions, and actions…"
) {
  await fireEvent.change(await canvas.findByPlaceholderText(placeholder), { target: { value } });
}
