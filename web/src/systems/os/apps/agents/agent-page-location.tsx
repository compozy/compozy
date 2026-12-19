import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_apps";
import { PageContent } from "@compozy/ui";

import {
  AgentAddPlace,
  AgentCheckInsEditor,
  AgentMemoryEditor,
  AgentPermissionsEditor,
  AgentStartingInstructions,
  AgentWhatItDoesEditor,
  AgentWhereItWorks,
  isAgentReadOnly,
  useAgentProfile,
  useAgentWindowScope,
  type AgentEditorPage,
  type AgentPayload,
} from "@/systems/agent";

import { AgentDetailLoading, AgentNotFound } from "./agent-detail-location";
import { AGENT_PAGE_SCROLL_CLASS } from "./agent-page-frame";
import { useAgentDetail, type UseAgentDetailResult } from "./use-agent-detail";
import { useOpenFileInEditor } from "../../hooks/use-open-file-in-editor";
import { useAgentDetailTopbar } from "./use-agent-detail-topbar";

function useAgentPageTitle(page: AgentEditorPage) {
  const locale = useLocale();
  const titles: Record<AgentEditorPage, string> = {
    "what-it-does": m.shell_apps_instructions({}, { locale }),
    "check-ins": m.shell_apps_heartbeat({}, { locale }),
    memory: m.shell_apps_memory({}, { locale }),
    where: m.shell_apps_where_it_works({}, { locale }),
    permissions: m.shell_apps_permissions({}, { locale }),
  };
  return titles[page];
}

function noPanel() {
  return undefined;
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
  const onOpenScript = useOpenFileInEditor();
  const props = {
    agent,
    onAddToProject: profile.onOpenWhere,
    onOpenScript,
    readOnly: isAgentReadOnly(agent),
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
  switch (page) {
    case "what-it-does":
      return (
        <>
          <AgentWhatItDoesEditor {...props} />
          <AgentStartingInstructions
            agent={agent}
            readOnly={props.readOnly}
            workspace={workspace}
          />
        </>
      );
    case "check-ins":
      return <AgentCheckInsEditor {...props} />;
    case "memory":
      return <AgentMemoryEditor {...props} />;
    case "permissions":
      return <AgentPermissionsEditor {...props} />;
    case "where":
      return (
        <AgentWhereItWorks
          actions={profile.placeActions}
          capacity={profile.capacity}
          places={profile.places}
        />
      );
  }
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
