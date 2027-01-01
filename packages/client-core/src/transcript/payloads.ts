import type { components } from "@compozy/client";

// Generated payloads that the transcript modules read.
export type TranscriptMarkerPayload = components["schemas"]["TranscriptMarkerPayload"];
export type SessionInputPayload = components["schemas"]["SessionInputPayload"];
export type PromptOriginPayload = NonNullable<SessionInputPayload["origin"]>;
