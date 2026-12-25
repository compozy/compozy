import { HttpResponse, type HttpHandler } from "msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { loginStatusFixture } from "@/systems/browser/mocks/browser-login-import";
import {
  browserStatusFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";

export const browserHandlers: HttpHandler[] = [
  compozyApiMock.get("/api/browser/engine", () =>
    HttpResponse.json(
      browserStatusFixture({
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
    )
  ),
  // The operator already answered the offer, so the start view shows no card.
  compozyApiMock.get("/api/browser/logins", () =>
    HttpResponse.json(loginStatusFixture({ offer: false }))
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
    HttpResponse.json(browserTabPageFixture())
  ),
  compozyApiMock.get("/api/workspaces/{workspace_id}/browser-journal", () =>
    HttpResponse.json({ entries: [], next_cursor: "" })
  ),
];
