import { storyAgentNames } from "@/storybook/fintech-scenario";
import type { AgentPayload } from "@/systems/agent/types";

const categoryByName: Record<string, string[]> = {
  [storyAgentNames.cto]: ["Engineering", "Leadership"],
  [storyAgentNames.platform]: ["Engineering", "Platform"],
  [storyAgentNames.frontend]: ["Engineering", "Platform"],
  [storyAgentNames.release]: ["Engineering", "Platform"],
  [storyAgentNames.cfo]: ["Finance"],
  [storyAgentNames.marketing]: ["Marketing", "Campaigns"],
  [storyAgentNames.copywriter]: ["Marketing", "Campaigns"],
  [storyAgentNames.product]: ["Product"],
  [storyAgentNames.support]: ["Support"],
  [storyAgentNames.fraud]: ["Risk", "Fraud"],
  [storyAgentNames.compliance]: ["Risk", "Compliance"],
};

export function withStoryAgentCategories(agents: AgentPayload[]): AgentPayload[] {
  return agents.map(agent => {
    const categoryPath = categoryByName[agent.name];
    return categoryPath ? { ...agent, category_path: categoryPath } : agent;
  });
}
