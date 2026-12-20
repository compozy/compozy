import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/agent";
import type { ReactNode } from "react";

import { CommandEmpty, CommandItem, CommandList, CommandSelectGroup, Eyebrow } from "@compozy/ui";

import { AgentCommandListSkeleton } from "./agent-command-list-skeleton";
import { AgentMark } from "./agent-mark";
import {
  buildAgentCategoryTree,
  formatCategoryLabel,
  type AgentCategoryFolderNode,
  type AgentCategoryNode,
} from "../lib/agent-category";
import { agentIdentityOf } from "../lib/agent-identity";
import type { AgentPayload } from "../types";

interface AgentCategoryGroup {
  key: string;
  heading: string;
  agents: AgentPayload[];
}

function collectGroups(
  nodes: AgentCategoryNode[],
  locale: Locale = getLocale()
): AgentCategoryGroup[] {
  const groups: AgentCategoryGroup[] = [];
  const rootAgents: AgentPayload[] = [];

  const visitFolder = (folder: AgentCategoryFolderNode) => {
    const direct: AgentPayload[] = [];
    for (const child of folder.children) {
      if (child.kind === "leaf") direct.push(child.agent);
      else visitFolder(child);
    }
    if (direct.length > 0) {
      groups.push({
        key: `category:${folder.segments.join("/")}`,
        heading: formatCategoryLabel(folder.segments),
        agents: direct,
      });
    }
  };

  for (const node of nodes) {
    if (node.kind === "folder") visitFolder(node);
    else rootAgents.push(node.agent);
  }
  if (rootAgents.length > 0) {
    groups.unshift({
      key: "agents:root",
      heading: m.agent_agents({}, { locale }),
      agents: rootAgents,
    });
  }
  return groups;
}

export interface AgentCommandListProps {
  agents: AgentPayload[];
  isSelected: (agent: AgentPayload) => boolean;
  onSelect: (agent: AgentPayload) => void;
  emptyState?: ReactNode;
  itemTestId?: (agent: AgentPayload) => string;
  /** Items rendered above the catalog groups, inside the same command list. */
  leadingItems?: ReactNode;
  /**
   * The catalog has not answered: row-shaped placeholders stand where the groups will be, and
   * the list never claims that nothing matches. Agents already in hand are listed as usual.
   */
  loading?: boolean;
  /** False where a runtime picker beside the list already names the provider. */
  showProvider?: boolean;
}

export function AgentCommandList({
  agents,
  isSelected,
  onSelect,
  emptyState: emptyStateProp,
  itemTestId,
  leadingItems,
  loading = false,
  showProvider = true,
}: AgentCommandListProps) {
  const locale = useLocale();
  const emptyState =
    emptyStateProp === undefined
      ? m.agent_no_agents_match_your_search({}, { locale })
      : emptyStateProp;

  const groups = collectGroups(buildAgentCategoryTree(agents), locale);

  if (loading && groups.length === 0) {
    // A listbox may hold only options, so the busy region follows the list instead of sitting in
    // it. The list stays mounted, empty or not: the search field's `aria-controls` points at it.
    return (
      <>
        <CommandList aria-busy="true">{leadingItems}</CommandList>
        <AgentCommandListSkeleton />
      </>
    );
  }

  return (
    <CommandList>
      <CommandEmpty data-testid="agent-command-empty">{emptyState}</CommandEmpty>
      {leadingItems}
      {groups.map(group => (
        <CommandSelectGroup
          key={group.key}
          heading={group.heading}
          data-testid={`agent-command-group-${group.key}`}
        >
          {group.agents.map(agent => {
            const selected = isSelected(agent);
            const categoryLabel = formatCategoryLabel(agent.category_path);
            const identity = agentIdentityOf(agent);
            return (
              <CommandItem
                key={agent.name}
                value={agentSearchKey(agent, categoryLabel, showProvider)}
                onSelect={() => onSelect(agent)}
                data-checked={selected ? "true" : "false"}
                data-testid={itemTestId ? itemTestId(agent) : `agent-command-item-${agent.name}`}
              >
                <div className="flex min-w-0 flex-1 items-center gap-2">
                  <AgentMark
                    aria-hidden="true"
                    appearance={identity.appearance}
                    label={identity.label}
                    quietIdle
                    size={16}
                    state="unknown"
                  />
                  <span className="truncate text-small-body text-fg">{identity.label}</span>
                  {showProvider ? (
                    <Eyebrow
                      className="text-muted-foreground"
                      data-testid={`agent-command-provider-${agent.name}`}
                    >
                      {agent.provider}
                    </Eyebrow>
                  ) : null}
                  {categoryLabel ? (
                    <Eyebrow
                      className="text-muted-foreground ml-auto truncate"
                      data-testid={`agent-command-category-${agent.name}`}
                    >
                      {categoryLabel}
                    </Eyebrow>
                  ) : null}
                </div>
              </CommandItem>
            );
          })}
        </CommandSelectGroup>
      ))}
    </CommandList>
  );
}

/** Search matches what the row shows: a hidden provider does not match. */
function agentSearchKey(agent: AgentPayload, categoryLabel: string, withProvider: boolean): string {
  const segments = [agent.name, agentIdentityOf(agent).label];
  if (withProvider) segments.push(agent.provider);
  if (categoryLabel) segments.push(categoryLabel);
  return segments.join(" ");
}
