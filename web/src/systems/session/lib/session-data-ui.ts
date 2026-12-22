import type { AgentEventPayload, CompozyPermissionData } from "@compozy/client-core";
import { makeAssistantDataUI } from "@assistant-ui/react";

import { CompozyEventDataRenderer, CompozyPermissionDataRenderer } from "./session-data-renderers";

export const CompozyPermissionDataUI = makeAssistantDataUI<CompozyPermissionData>({
  name: "compozy-permission",
  render: CompozyPermissionDataRenderer,
});

export const CompozyEventDataUI = makeAssistantDataUI<AgentEventPayload>({
  name: "compozy-event",
  render: CompozyEventDataRenderer,
});
