import { PageContent } from "@compozy/ui";

import {
  AgentAddPlace,
  AgentCheckInsEditor,
  AgentDeliveriesPage,
  AgentMemoryEditor,
  AgentMovedNotice,
  AgentPermissionsEditor,
  AgentStartingInstructions,
  AgentWhatItDoesEditor,
  AgentWhereItWorks,
  type AgentEditorPage,
  type AgentEditorProps,
  type AgentPayload,
} from "@/systems/agent";

import { AgentDetailLoading } from "./agent-detail-loading";
import { AgentNotFound } from "./agent-detail-location";
import { AGENT_PAGE_SCROLL_CLASS } from "./agent-page-frame";
import { useAgentDetail, type UseAgentDetailResult } from "./use-agent-detail";
import { useAgentPageTitle } from "../../hooks/use-agent-page-title";
import { useAgentDetailTopbar } from "./use-agent-detail-topbar";
import { useAgentPage } from "./use-agent-page";

/** The pages that write a file of the agent. A move locks them for the project of the window. */
function pageEditor(
  page: AgentEditorPage,
  agent: AgentPayload,
  { locked, ...props }: AgentEditorProps & { locked: boolean }
) {
  switch (page) {
    case "what-it-does":
      return (
        <>
          <AgentWhatItDoesEditor {...props} />
          <AgentStartingInstructions
            agent={agent}
            readOnly={props.readOnly}
            workspace={props.workspace}
          />
        </>
      );
    case "check-ins":
      return <AgentCheckInsEditor {...props} />;
    case "memory":
      return <AgentMemoryEditor {...props} locked={locked} />;
    case "permissions":
      return <AgentPermissionsEditor {...props} />;
    default:
      return null;
  }
}

function PageBody({
  agent,
  page,
  detail,
}: {
  agent: AgentPayload;
  page: AgentEditorPage;
  detail: UseAgentDetailResult;
}) {
  const { profile, moved, editor: props } = useAgentPage(agent, detail.active);
  useAgentDetailTopbar(detail, agent.name, useAgentPageTitle(page), {
    actions:
      page === "where" ? (
        <AgentAddPlace
          add={profile.add}
          name={agent.name}
          places={profile.places}
          primary
          provider={agent.provider || null}
        />
      ) : undefined,
  });
  const editor = pageEditor(page, agent, { ...props, locked: moved !== null });
  if (editor) {
    return (
      <>
        {moved ? <AgentMovedNotice place={moved} /> : null}
        {editor}
      </>
    );
  }
  return page === "deliveries" ? (
    <AgentDeliveriesPage agent={agent} key={agent.name} state={profile.state} />
  ) : (
    <AgentWhereItWorks
      actions={profile.placeActions}
      capacity={profile.capacity}
      places={profile.places}
    />
  );
}

/** A focused page of the agent, with the crumb back to its home. */
export function AgentPageLocation({ name, page }: { name: string; page: AgentEditorPage }) {
  const detail = useAgentDetail(name);
  useAgentDetailTopbar(detail, name, useAgentPageTitle(page), { publish: !detail.agent });
  if (detail.agentLoading) return <AgentDetailLoading />;
  if (detail.agentError || !detail.agent) {
    return <AgentNotFound error={detail.agentError} name={name} onBack={detail.onBackToAgents} />;
  }
  return (
    <div className={AGENT_PAGE_SCROLL_CLASS}>
      <PageContent className="max-w-5xl">
        <PageBody agent={detail.agent} detail={detail} page={page} />
      </PageContent>
    </div>
  );
}
