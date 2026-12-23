/** Display names of the agents. The read model carries only `agent_name`. */
export const AGENTS: Record<string, string> = {
  triage: "Triage",
  investigator: "Investigator",
  orchestrator: "Orchestrator",
  implementer: "Implementer",
  "letter-writer": "Letter Writer",
  translator: "Translator",
  "content-lead": "Content Lead",
  "spec-cycle-lead": "Spec Cycle Lead",
  "slice-worker": "Slice Worker",
  "stock-auditor": "Stock Auditor",
  "billing-watch": "Billing Watch",
};

export const agentName = (name: string) => AGENTS[name] ?? name;
