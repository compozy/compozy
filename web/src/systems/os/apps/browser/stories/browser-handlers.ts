import { HttpResponse, type HttpHandler } from "msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

export const browserHandlers: HttpHandler[] = [
  compozyApiMock.get("/api/browser/engine", () =>
    HttpResponse.json({
      active_tabs: 0,
      desktop_bridge: false,
      dev_servers: [],
      engine: {
        state: "installed",
        version: "131.0.6778.85",
        executable_path: "/opt/chromium/chrome",
        remediation_command: "",
        bytes_downloaded: 0,
        bytes_total: 0,
      },
    })
  ),
  compozyApiMock.get("/api/workspaces/{workspace_id}/browser-profiles", () =>
    HttpResponse.json({
      profiles: [{ id: "default", kind: "persistent", name: "Default", cookie_count: 0 }],
    })
  ),
  compozyApiMock.get("/api/workspaces/{workspace_id}/browser-vault-policies", () =>
    HttpResponse.json({ policies: [] })
  ),
  compozyApiMock.get("/api/workspaces/{workspace_id}/browser-servers", () =>
    HttpResponse.json({ servers: [] })
  ),
  compozyApiMock.get("/api/workspaces/{workspace_id}/browsers", () =>
    HttpResponse.json({ tabs: [], next_cursor: "" })
  ),
  compozyApiMock.get("/api/workspaces/{workspace_id}/browser-journal", () =>
    HttpResponse.json({ entries: [], next_cursor: "" })
  ),
];
