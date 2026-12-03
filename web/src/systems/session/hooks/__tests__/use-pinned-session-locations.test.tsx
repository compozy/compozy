// Invariant (#2136): a Pinned row's location reads its computer's session folders and project
// folders, except on a computer that is offline or that the window cannot operate: those pins
// keep the location the cache already holds and send no request (as `useSessionFolders`, F10/F11).
// Owning layer: hooks (systems/session/hooks).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/session-folders-api", () => ({ fetchSessionFolders: vi.fn() }));
vi.mock("../../adapters/workspace-layout-api", () => ({ fetchWorkspaceLayout: vi.fn() }));

import { fetchSessionFolders } from "../../adapters/session-folders-api";
import { fetchWorkspaceLayout } from "../../adapters/workspace-layout-api";
import { sessionFoldersOptions, workspaceLayoutOptions } from "../../lib/session-catalog-options";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { usePinnedSessionLocations } from "../use-pinned-session-locations";

const REMOTE = "cmp_devbox";
const WORKSPACE = "ws_remote";
const project = { kind: "project" as const, name: "compozy" };
const badgeOf = () => project;

const folder = (id: string, name: string) => ({
  id,
  name,
  position: 0,
  profile_id: "default",
  session_count: 1,
  workspace_id: WORKSPACE,
  created_at: "2026-11-18T09:00:00Z",
  updated_at: "2026-11-18T09:00:00Z",
});

const pin = (id: string, computerId?: string): SessionPayload => ({
  ...primarySessionFixture,
  id,
  workspace_id: WORKSPACE,
  folder_id: "sf-releases",
  pinned_at: "2026-11-18T09:00:00Z",
  ...(computerId ? { computerId } : {}),
});

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
}

describe("usePinnedSessionLocations", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchSessionFolders).mockResolvedValue([folder("sf-releases", "Releases")] as never);
    vi.mocked(fetchWorkspaceLayout).mockResolvedValue({
      folders: [{ ...folder("wf-clients", "Clients"), workspace_count: 1 }],
      placements: [{ workspace_id: WORKSPACE, folder_id: "wf-clients", position: 0 }],
    } as never);
  });

  it("Should keep an unreadable computer's cached location and send it no request", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const remote = pin("remote", REMOTE);
    const profile = remote.profile_name;
    // Read while the computer was online; it has since gone offline (or became read-only).
    client.setQueryData(
      sessionFoldersOptions({ workspaceId: WORKSPACE, profile }, REMOTE).queryKey,
      [folder("sf-releases", "Releases")] as never
    );
    client.setQueryData(workspaceLayoutOptions(profile, REMOTE).queryKey, {
      folders: [{ ...folder("wf-clients", "Clients"), workspace_count: 1 }],
      placements: [{ workspace_id: WORKSPACE, folder_id: "wf-clients", position: 0 }],
    } as never);
    const { result } = renderHook(
      () => usePinnedSessionLocations([remote], badgeOf, session => session.id !== "remote"),
      { wrapper: wrap(client) }
    );
    await act(async () => {});

    expect(result.current(remote)).toEqual({
      workspaceFolder: "Clients",
      project,
      sessionFolder: "Releases",
    });
    // Cached data past its stale time still sends nothing.
    await act(() => client.invalidateQueries());
    expect(fetchSessionFolders).not.toHaveBeenCalled();
    expect(fetchWorkspaceLayout).not.toHaveBeenCalled();
  });

  it("Should read a readable computer's session folders and project folders", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const local = pin("local");
    const { result } = renderHook(() => usePinnedSessionLocations([local], badgeOf), {
      wrapper: wrap(client),
    });

    await waitFor(() =>
      expect(result.current(local)).toEqual({
        workspaceFolder: "Clients",
        project,
        sessionFolder: "Releases",
      })
    );
    expect(fetchSessionFolders).toHaveBeenCalledOnce();
    expect(fetchWorkspaceLayout).toHaveBeenCalledOnce();
  });
});
