import type { components } from "@compozy/client";
import { HttpResponse } from "msw";

export function sessionNotFoundResponse(id: string) {
  return HttpResponse.json<components["schemas"]["ErrorPayload"]>(
    { error: `Session not found: ${id}`, code: "session_not_found" },
    { status: 404 }
  );
}
