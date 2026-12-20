import { Plug } from "@compozy/ui/icons";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { Pill, ToolCallRow } from "@compozy/ui";

import { calls, permissions } from "../unified-tool-calls-shared/fixtures";
import { AgentTurn, UnifiedTranscriptFrame, UserTurn } from "../unified-tool-calls-shared/frame";
import { UnifiedWorkGroup } from "../unified-tool-calls-shared/group";
import { UnifiedToolInspector } from "../unified-tool-calls-shared/inspector";
import { PermissionReceipt } from "../unified-tool-calls-shared/permissions";
import { UnifiedToolRow } from "../unified-tool-calls-shared/row";
import type { PermissionFixture, ToolFixture } from "../unified-tool-calls-shared/types";
import { useTranscriptCopy } from "../unified-tool-calls-shared/use-transcript-copy";

export const meta = definePrototype({
  title: "Quiet Approvals, Turn Audit & Inspector",
  spec: "unified-tool-calls",
  surface: "S3",
  route: "/sessions/sess-permissions",
  states: [
    { id: "quiet-matched-approval", label: "Policy and rule approvals in tool details" },
    { id: "turn-permissions-audit", label: "Collapsed and expanded turn audits" },
    { id: "visible-decisions", label: "Manual approvals, denials and timeouts" },
    { id: "expanded-inspector", label: "Failed command and declined MCP call" },
  ],
});

const matchedApprovals = [permissions.matched, permissions.matchedHosted];
const firstTurnEntries = [calls.read, calls.toolSearch];
const firstTurnPermissions = [permissions.policy];
const secondTurnEntries = [calls.listPosts, calls.getPost];
const secondTurnPermissions = [permissions.rule];
const deniedPermissions = [permissions.denied];

export function QuietMatchedApproval() {
  return (
    <UnifiedTranscriptFrame title="Consultar a agenda">
      <UserTurn>Procure a ferramenta de agendamento e conte as publicações agendadas.</UserTurn>
      <div className="min-w-0">
        <UnifiedToolRow call={calls.toolSearch} permissions={matchedApprovals} defaultExpanded />
        <UnifiedToolRow call={calls.listPosts} permissions={matchedApprovals} defaultExpanded />
      </div>
      <AgentTurn>A agenda tem 24 publicações entre 21 de dezembro e 13 de janeiro.</AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

export function TurnPermissionsAuditState() {
  return (
    <UnifiedTranscriptFrame title="Conferir o agendamento">
      <UserTurn>Leia o roteiro e procure as ferramentas de agendamento.</UserTurn>
      <UnifiedWorkGroup
        entries={firstTurnEntries}
        permissions={firstTurnPermissions}
        defaultExpanded
      />
      <AgentTurn>
        Posso consultar a agenda completa ou verificar uma publicação específica.
      </AgentTurn>
      <UserTurn>Confira se o post 029 está agendado e me diga o horário.</UserTurn>
      <UnifiedWorkGroup
        entries={secondTurnEntries}
        permissions={secondTurnPermissions}
        defaultExpanded
        defaultAuditExpanded
      />
      <AgentTurn>
        O post 029 está agendado para 21 de dezembro às 9h, no horário de Brasília.
      </AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

const deleteDraft = {
  ...calls.declined,
  id: "deny-delete-draft",
  toolName: "mcp__pedronauck_app__content_delete_post",
  friendlyVerb: "Delete draft",
  target: "draft_030",
  input: { id: "draft_030" },
  output: '{"error":{"reason_codes":["rule_denied"]}}',
} satisfies ToolFixture;

const ruleDenial = {
  id: "denied-by-rule",
  provider_tool_call_id: deleteDraft.id,
  subject: "content_delete_post",
  decision: "reject-always",
  resolved_by: "rule",
  minutesAgo: 4,
} satisfies PermissionFixture;

export function VisibleDecisions() {
  return (
    <UnifiedTranscriptFrame title="Atualizar as publicações">
      <UserTurn>Salve a agenda, publique o post 029 e exclua o rascunho 030.</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <div>
          <UnifiedToolRow call={calls.write} />
          <PermissionReceipt permission={permissions.manual} />
        </div>
        <div>
          <DeclinedPublishRow />
          <PermissionReceipt permission={permissions.denied} />
        </div>
        <div>
          <UnifiedToolRow call={deleteDraft} />
          <PermissionReceipt permission={ruleDenial} />
        </div>
      </div>
      <UserTurn>Remova a cópia local da agenda e envie as alterações para o Git.</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <div>
          <UnifiedToolRow call={calls.timedOut} />
          <PermissionReceipt permission={permissions.timeout} />
        </div>
        <PermissionReceipt permission={permissions.standalone} />
        <AgentTurn>
          A cópia local permanece em `content/lab/agenda.json`. O envio foi recusado.
        </AgentTurn>
      </div>
    </UnifiedTranscriptFrame>
  );
}

const command = `python3 -c "
from pathlib import Path
script = Path('content/lab/fala.txt').read_text()
print(len(script.split()), 'words')
if 'duration=' not in script:
    raise SystemExit('fala.txt: missing duration')"`;

const durationCheck = {
  ...calls.failedShell,
  // Keep the full command in the structured Input section.
  command: undefined,
  input: { CommandLine: command },
  output: "342 words",
} satisfies ToolFixture;

// UnifiedToolRow attaches only automatic approvals. This inspector also shows the denial.
function DeclinedPublishRow({ defaultExpanded = false }: { defaultExpanded?: boolean }) {
  const t = useTranscriptCopy();
  const call = calls.declined;
  return (
    <ToolCallRow
      className="[&_[data-slot=tool-call-row-preview]]:wrap-anywhere [&_[data-slot=tool-call-row-preview]]:whitespace-normal"
      data-call-id={call.id}
      data-outcome={call.outcome}
      icon={Plug}
      toolName={<span>{call.friendlyVerb}</span>}
      preview={call.target}
      status="stopped"
      defaultExpanded={defaultExpanded}
      statLabel={call.server + " · " + t.declined}
      stat={
        <>
          <Pill mono size="sm" tone="neutral">
            {call.server}
          </Pill>
          <Pill size="xs" tone="neutral">
            {t.declined}
          </Pill>
        </>
      }
    >
      <UnifiedToolInspector call={call} permissions={deniedPermissions} />
    </ToolCallRow>
  );
}

export function ExpandedInspector() {
  return (
    <UnifiedTranscriptFrame title="Revisar a publicação">
      <UserTurn>
        Conte as palavras do roteiro e confira a duração. Tente publicar o post 029.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <UnifiedToolRow call={durationCheck} defaultExpanded />
        <div>
          <DeclinedPublishRow defaultExpanded />
          <PermissionReceipt permission={permissions.denied} />
        </div>
      </div>
      <AgentTurn>
        O roteiro tem 342 palavras. Falta a duração em `fala.txt`. A política impediu a publicação.
      </AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

export default function PermissionsAndInspectorPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "turn-permissions-audit":
      return <TurnPermissionsAuditState />;
    case "visible-decisions":
      return <VisibleDecisions />;
    case "expanded-inspector":
      return <ExpandedInspector />;
    default:
      return <QuietMatchedApproval />;
  }
}
