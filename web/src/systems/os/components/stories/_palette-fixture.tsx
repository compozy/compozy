import { QueryClient } from "@tanstack/react-query";
import { HttpResponse } from "msw";
import { fireEvent, fn, type within } from "storybook/test";

import { useComputers } from "@/systems/computers";
import { closeProfileDialog, resetProfileViews } from "@/systems/profiles";
import { createSessionCreateStore, SessionCreateProvider } from "@/systems/session";
import {
  sessionFixtures,
  sessionListSearchProjects,
  sessionSearchHandler,
  sessionSearchPreviewHandler,
  sessionSearchTalkFixtures,
  type SessionSearchHandlerOptions,
} from "@/systems/session/mocks";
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
import {
  paletteSessionFilter,
  paletteSessionFilterCounts,
  type PaletteSessionFilterId,
} from "../../lib/palette-session-filters";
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

/** The state filter of a catalog read, by the parameters that the Sessions view sends. */
function requestedState(params: URLSearchParams): PaletteSessionFilterId {
  if (params.get("attention") === "true") return "needs-you";
  switch (params.get("badge")) {
    case "running":
      return "working";
    case "done":
      return "finished";
    case "idle":
      return "idle";
    default:
      return "all";
  }
}

function inProject(sessions: readonly SessionFixture[], params: URLSearchParams) {
  const workspace = params.get("workspace_id")?.trim();
  return workspace === undefined
    ? sessions
    : sessions.filter(
        session => session.workspace_id === workspace || session.workspace_path === workspace
      );
}

/** The archive is a list of its own, and a session in Later is in neither. */
function inArchive(sessions: readonly SessionFixture[], params: URLSearchParams) {
  const archived = params.get("archive") === "only";
  return sessions.filter(session =>
    archived ? Boolean(session.archived_at) : !session.archived_at && !session.later
  );
}

/** The session list and its counts, over one set of sessions. */
function sessionCatalogHandlers(sessions: readonly SessionFixture[]) {
  return [
    compozyApiMock.get("/api/sessions/facets", ({ request }) => {
      const params = new URL(request.url).searchParams;
      const counts = paletteSessionFilterCounts(inArchive(inProject(sessions, params), params));
      return HttpResponse.json({
        facets: {
          terminal_approvals: 0,
          instances_needing_attention: 0,
          all: counts.all,
          needs_you: counts["needs-you"],
          working: counts.working,
          finished: counts.finished,
          idle: counts.idle,
          board: {
            needs_you: counts["needs-you"],
            working: counts.working,
            waiting: 0,
            in_review: 0,
            done: counts.finished,
          },
        },
        by_workspace: [],
        by_profile: [],
        later: 0,
      });
    }),
    compozyApiMock.get("/api/sessions", ({ request }) => {
      const url = new URL(request.url);
      const filter = paletteSessionFilter(requestedState(url.searchParams));
      // A linked computer has no session of its own in these stories.
      const listed = url.pathname.startsWith("/c/")
        ? []
        : inArchive(inProject(sessions, url.searchParams), url.searchParams).filter(session =>
            filter.matches(session, "en")
          );
      return HttpResponse.json({
        sessions: listed,
        page: { has_more: false, limit: 100, total: listed.length },
      });
    }),
  ];
}

export interface PaletteSearchOptions extends Omit<SessionSearchHandlerOptions, "sessions"> {
  /** The previews find that the message left the session. */
  readonly gone?: boolean;
}

/** Several projects with conversations to search, by the names that the rows show. */
export function paletteSearchHandlers({ gone, ...options }: PaletteSearchOptions = {}) {
  const names = new Map(sessionListSearchProjects.map(({ id, name }) => [id, name]));
  const newestFirst = sessionSearchTalkFixtures
    .map(entry => entry.session)
    .sort((left, right) => right.updated_at.localeCompare(left.updated_at));
  return storybookMswParameters({
    workspace: [
      compozyApiMock.get("/api/workspaces", () =>
        HttpResponse.json({
          workspaces: workspaceFixtures.flatMap(workspace => {
            const name = names.get(workspace.id);
            return name === undefined ? [] : [{ ...workspace, name }];
          }),
        })
      ),
    ],
    os: [
      compozyApiMock.get("/api/cmd-palette/rank-signals", () =>
        HttpResponse.json(cmdPaletteRankSignalsFixture)
      ),
    ],
    settings: [compozyApiMock.get("/api/settings/shell", () => HttpResponse.json(shellSettings()))],
    session: [
      sessionSearchHandler({ ...options, sessions: sessionSearchTalkFixtures }),
      sessionSearchPreviewHandler({ gone, sessions: sessionSearchTalkFixtures }),
      ...sessionCatalogHandlers(newestFirst),
    ],
  });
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
      sessionSearchHandler({ sessions: sessions.map(session => ({ session, messages: [] })) }),
      sessionSearchPreviewHandler(),
      ...sessionCatalogHandlers(sessions),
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

/** Reads the linked computers, as the shell does before the palette opens. */
function LinkedComputers() {
  useComputers();
  return null;
}

/** The production palette over the desktop, with the registry that a story's profile sees. */
export function PaletteStory({
  args,
  linkedComputers = false,
  registry = STORY_REGISTRY,
}: {
  args: PaletteArgs;
  linkedComputers?: boolean;
  registry?: PaletteRegistry;
}) {
  return (
    <OsShellContext.Provider value={STORY_SHELL}>
      <CmdPaletteRegistryProvider registry={registry}>
        <SessionCreateProvider store={STORY_SESSION_CREATE_STORE}>
          {linkedComputers ? <LinkedComputers /> : null}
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
  placeholder = "Search apps, sessions, messages, and actions…"
) {
  await fireEvent.change(await canvas.findByPlaceholderText(placeholder), { target: { value } });
}
