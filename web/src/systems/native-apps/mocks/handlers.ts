import { HttpResponse, type HttpHandler } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import { nativeAppGrantFixtures, nativeAppStatusFixture } from "./fixtures";

/** The switch is off at first, as on a new computer. A story replaces the reads that it shows. */
export const handlers: HttpHandler[] = [
  compozyApiMock.get("/api/native-apps/status", () =>
    HttpResponse.json({
      status: {
        ...nativeAppStatusFixture,
        enabled: false,
        state: "off",
        apps: [],
        permissions: [],
      },
    })
  ),
  compozyApiMock.get("/api/native-apps/grants", () =>
    HttpResponse.json({ grants: nativeAppGrantFixtures })
  ),
  compozyApiMock.put("/api/native-apps/grants", () => HttpResponse.json({})),
  compozyApiMock.delete("/api/native-apps/grants", () => HttpResponse.json({})),
  compozyApiMock.post("/api/native-apps/stop", () => HttpResponse.json({})),
];
