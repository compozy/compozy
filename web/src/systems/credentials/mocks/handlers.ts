import { HttpResponse, type HttpHandler } from "msw";

import { storySessionIds } from "@/storybook/fintech-scenario";
import { compozyApiMock } from "@/storybook/openapi-msw";

import {
  activeApproverFixture,
  credentialGrantFixture,
  credentialSourceFixture,
  credentialUseFixture,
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
  compozyApiMock.get("/api/credentials/grants", () =>
    HttpResponse.json({
      grants: [credentialGrantFixture({ session_id: storySessionIds.frontend })],
      next_cursor: "",
    })
  ),
  compozyApiMock.get("/api/credentials/uses", () =>
    HttpResponse.json({
      uses: [
        credentialUseFixture({ session_id: storySessionIds.frontend }),
        credentialUseFixture({
          use_id: "cus_sudo",
          session_id: storySessionIds.frontend,
          fields: [{ item: "Mac Studio", label: "password", kind: "concealed" }],
          destination: JSON.stringify({ kind: "prompt", terminal_id: "term_1", program: "sudo" }),
          result: "failed",
          error_code: "credential_source_unavailable",
        }),
      ],
      next_cursor: "",
    })
  ),
  compozyApiMock.get("/api/credentials/requests", () =>
    HttpResponse.json({ requests: [], recent: [], next_cursor: "" })
  ),
];
