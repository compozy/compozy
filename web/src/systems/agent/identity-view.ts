// Public identity helpers for views that receive their catalog from the host.
export { AgentMark } from "./components/agent-mark";
export { useAgentIdentityView } from "./hooks/use-agent-identity-view";
export { humanizeAgentSlug } from "./lib/agent-identity";
export {
  AgentIdentityCatalogContext,
  AgentIdentityScopeContext,
} from "./lib/agent-identity-context";
