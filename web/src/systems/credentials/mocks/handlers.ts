import { HttpResponse, type HttpHandler } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";

import {
  activeApproverFixture,
  credentialSourceFixture,
  pendingApproverFixture,
  signingContextFixture,
} from "./fixtures";

export const handlers: HttpHandler[] = [
  compozyApiMock.get("/api/credentials/source", () => HttpResponse.json(credentialSourceFixture())),
  compozyApiMock.get("/api/credentials/signing-context", () =>
    HttpResponse.json(signingContextFixture())
  ),
  compozyApiMock.get("/api/credentials/approvers", () =>
    HttpResponse.json({ approvers: [activeApproverFixture(), pendingApproverFixture()] })
  ),
  compozyApiMock.get("/api/credentials/requests", () =>
    HttpResponse.json({ requests: [], recent: [], next_cursor: "" })
  ),
];
