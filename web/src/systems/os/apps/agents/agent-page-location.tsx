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
  isAgentReadOnly,
  useAgentMovedPlace,
  useAgentProfile,
  useAgentWindowScope,
  type AgentEditorPage,
  type AgentEditorProps,
  type AgentPayload,
} from "@/systems/agent";

import { AgentDetailLoading } from "./agent-detail-loading";
import { AgentNotFound } from "./agent-detail-location";
import { AGENT_PAGE_SCROLL_CLASS } from "./agent-page-frame";
import { useAgentDetail, type UseAgentDetailResult } from "./use-agent-detail";
import { useAgentPageTitle } from "../../hooks/use-agent-page-title";
import { useOpenFileInEditor } from "../../hooks/use-open-file-in-editor";
import { useAgentDetailTopbar } from "./use-agent-detail-topbar";

function noPanel() {
  return undefined;
}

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
  const { workspace } = useAgentWindowScope();
  const profile = useAgentProfile({
    agent,
    panel: null,
    setPanel: noPanel,
    active: detail.active,
    memorySummary: "",
  });
  const moved = useAgentMovedPlace(agent, workspace);
  const onOpenScript = useOpenFileInEditor();
  const props = {
    agent,
    onAddToProject: profile.onOpenWhere,
    onOpenScript,
    readOnly: isAgentReadOnly(agent) || moved !== null,
    state: profile.state,
    workspace,
  };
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
