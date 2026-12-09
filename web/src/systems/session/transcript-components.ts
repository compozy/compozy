// Transcript components: tool-bound cards and failure notices drawn from persisted snapshots.
export { ComponentBlockRow, type ComponentBlockRowProps } from "./components/component-block-row";
export type { SessionComponentPart } from "./lib/component-part";
// Agent `openui` fences: the message context the timeline provides and the host each text part reads.
export { useSessionOpenUIHost } from "./hooks/use-session-openui-host";
export { SessionOpenUIActionScope } from "./components/session-openui-action-scope";
// Operator messages a card sent: the "via" label under the bubble.
export { ComponentMessageVia } from "./components/component-message-via";
export { componentMessageOrigin, type ComponentMessageOrigin } from "./lib/session-message-payload";
export { sessionOpenUIMessage, type SessionOpenUIMessage } from "./lib/session-openui";
export { SessionOpenUIMessageContext } from "./lib/session-openui-message-context-value";
