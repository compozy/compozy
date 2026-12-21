import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { calls, compozyNativeCalls, permissions } from "../unified-tool-calls-shared/fixtures";
import { AgentTurn, UnifiedTranscriptFrame, UserTurn } from "../unified-tool-calls-shared/frame";
import { UnifiedWorkGroup } from "../unified-tool-calls-shared/group";
import { PermissionReceipt } from "../unified-tool-calls-shared/permissions";
import { UnifiedToolRow } from "../unified-tool-calls-shared/row";
import type { PermissionFixture, ToolFixture } from "../unified-tool-calls-shared/types";

export const meta = definePrototype({
  title: "Quiet Approvals, Turn Audit & Inspector",
  spec: "unified-tool-calls",
  surface: "S3",
  route: "/sessions/sess-permissions",
  states: [
    { id: "quiet-matched-approval", label: "Policy and rule approvals in tool details" },
    { id: "turn-permissions-audit", label: "Collapsed and expanded turn audits" },
    { id: "visible-decisions", label: "Manual approvals, denials and timeouts" },
    { id: "expanded-inspector", label: "Command, file diff, subagent steps and declined MCP call" },
  ],
});

const matchedApprovals = [permissions.matched, permissions.matchedHosted];
const firstTurnEntries = [calls.read, calls.toolSearch];
const firstTurnPermissions = [permissions.policy];
const secondTurnEntries = [calls.listPosts, calls.getPost];
const secondTurnPermissions = [permissions.rule];

export function QuietMatchedApproval() {
  return (
    <UnifiedTranscriptFrame title="Consultar a agenda">
      <UserTurn>Procure a ferramenta de agendamento e conte as publicações agendadas.</UserTurn>
      <div className="flex min-w-0 flex-col gap-2">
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
      <div className="flex min-w-0 flex-col gap-3">
        <UserTurn>Leia o roteiro e procure as ferramentas de agendamento.</UserTurn>
        <UnifiedWorkGroup
          entries={firstTurnEntries}
          permissions={firstTurnPermissions}
          defaultExpanded
        />
        <AgentTurn>
          Posso consultar a agenda completa ou verificar uma publicação específica.
        </AgentTurn>
      </div>
      <div className="flex min-w-0 flex-col gap-3">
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
      </div>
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
      <UserTurn>
        Salve a agenda, publique o post 029 e exclua o rascunho 030. Remova a cópia local da agenda
        e envie as alterações para o Git.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-2.5">
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.write} />
          <PermissionReceipt permission={permissions.manual} paired />
        </div>
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.declined} />
          <PermissionReceipt permission={permissions.denied} paired />
        </div>
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={deleteDraft} />
          <PermissionReceipt permission={ruleDenial} paired />
        </div>
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.timedOut} />
          <PermissionReceipt permission={permissions.timeout} paired />
        </div>
        <PermissionReceipt permission={permissions.standalone} standalone />
      </div>
      <AgentTurn>
        A cópia local permanece em `content/lab/agenda.json`. O envio foi recusado.
      </AgentTurn>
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
  command,
  target: 'python3 -c "…"',
  input: { CommandLine: command, Cwd: calls.failedShell.cwd },
  output: "342 words",
  error: "fala.txt: missing duration",
} satisfies ToolFixture;

export function ExpandedInspector() {
  return (
    <UnifiedTranscriptFrame title="Revisar a publicação">
      <UserTurn>
        Confira a duração do roteiro. Corrija o registro de permissões e peça uma revisão do
        alinhamento dos recibos. Tente publicar o post 029.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <UnifiedToolRow call={durationCheck} defaultExpanded />
        <UnifiedToolRow call={calls.edit} defaultExpanded />
        <UnifiedToolRow call={compozyNativeCalls.subagentDelegate} defaultExpanded />
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.declined} defaultExpanded />
          <PermissionReceipt permission={permissions.denied} paired />
        </div>
      </div>
      <AgentTurn>
        O roteiro tem 342 palavras e não informa a duração. Corrigi o registro de permissões. A
        revisão identificou um desvio de 7 px nos recibos. A política impediu a publicação.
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
