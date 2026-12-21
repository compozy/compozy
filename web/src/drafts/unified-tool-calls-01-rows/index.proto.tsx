import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { Eyebrow } from "@compozy/ui";

import {
  brandMcpCalls,
  calls,
  compozyNativeCalls,
  harnessCalls,
  liveCalls,
  permissions,
} from "../unified-tool-calls-shared/fixtures";
import {
  AgentTurn,
  HarnessLogo,
  UnifiedTranscriptFrame,
  UserTurn,
} from "../unified-tool-calls-shared/frame";
import { PermissionReceipt } from "../unified-tool-calls-shared/permissions";
import { UnifiedToolRow } from "../unified-tool-calls-shared/row";
import { iconWell } from "../unified-tool-calls-shared/transcript-layout";
import type { Harness } from "../unified-tool-calls-shared/types";

export const meta = definePrototype({
  title: "Cross-Harness Tool Rows & Outcomes",
  spec: "unified-tool-calls",
  surface: "S1",
  route: "/sessions/sess-content",
  states: [
    { id: "cross-harness", label: "AGY, Claude, Codex and Gemini" },
    { id: "native-tools", label: "Native tools, delegation and progress" },
    { id: "mcp-tools", label: "GitHub, Linear, Slack and custom tools" },
    { id: "failed-shell", label: "Failed multiline command" },
    { id: "outcomes", label: "Declined, timed out, stopped and failed" },
    { id: "smart-disclosure", label: "Static and expandable rows" },
  ],
});

const harnesses = Object.keys(harnessCalls) as Harness[];
const rowStack = "flex min-w-0 flex-col gap-1";

export function CrossHarness() {
  return (
    <UnifiedTranscriptFrame title="Conferir o agendamento">
      <UserTurn>
        Confira o roteiro, o estado do Git e as ferramentas de agendamento nos quatro ambientes.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-5">
        {harnesses.map(harness => (
          <section key={harness} aria-label={harness} className={rowStack}>
            <h2 className="flex items-center gap-2 px-1">
              <span className={iconWell}>
                <HarnessLogo harness={harness} />
              </span>
              <Eyebrow className="text-muted-foreground">{harness}</Eyebrow>
            </h2>
            {harnessCalls[harness].map(call => (
              <UnifiedToolRow key={call.id} call={call} />
            ))}
          </section>
        ))}
      </div>
      <AgentTurn>
        Os quatro ambientes leem o mesmo roteiro. O Git mostra uma alteração em `fala.txt` e um
        arquivo novo, `agenda.json`.
      </AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

const searchInProgress = {
  ...liveCalls["input-available"],
  id: "search-live",
  target: "publish post",
  input: { query: "publish post" },
};

export function NativeTools() {
  return (
    <UnifiedTranscriptFrame title="Revisar ferramentas e exportar a sessão" isRunning>
      <UserTurn>
        Procure as ferramentas de agendamento. Prepare a revisão do PR #2388 e delegue a análise do
        alinhamento dos recibos.
      </UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={calls.toolSearch} defaultExpanded />
        <UnifiedToolRow call={compozyNativeCalls.skillView} />
        <UnifiedToolRow call={compozyNativeCalls.worktreeCreate} />
        <UnifiedToolRow call={compozyNativeCalls.monitorCreate} />
        <UnifiedToolRow call={compozyNativeCalls.browserNavigate} />
        <UnifiedToolRow call={compozyNativeCalls.sessionPrompt} />
        <UnifiedToolRow call={compozyNativeCalls.subagentDelegate} defaultExpanded />
        <UnifiedToolRow call={compozyNativeCalls.todoUpdate} defaultExpanded />
      </div>
      <UserTurn>
        Agora procure a ferramenta de publicação. Exporte a sessão em Markdown e JSON.
      </UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={calls.redacted} />
        <UnifiedToolRow call={calls.exportDone} />
        <UnifiedToolRow call={searchInProgress} />
        <UnifiedToolRow call={calls.exportRunning} />
      </div>
    </UnifiedTranscriptFrame>
  );
}

export function McpTools() {
  return (
    <UnifiedTranscriptFrame title="Revisar publicações">
      <UserTurn>
        Confira o PR #2388, registre o problema no Linear e avise o time no Slack.
      </UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={brandMcpCalls.githubPr} />
        <UnifiedToolRow call={brandMcpCalls.linearIssue} />
        <UnifiedToolRow call={brandMcpCalls.slackPost} />
      </div>
      <UserTurn>Compare a agenda com o rascunho privado. Inclua o editor na revisão.</UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={calls.extension} />
        <UnifiedToolRow call={calls.listPosts} />
        <UnifiedToolRow call={calls.getPost} defaultExpanded />
        <UnifiedToolRow call={calls.suppressed} />
      </div>
      <UserTurn>Confira a lista mais uma vez antes de fechar.</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <UnifiedToolRow call={calls.plainList} />
        <AgentTurn>
          A agenda tem 24 publicações. O rascunho privado continua fora da lista.
        </AgentTurn>
      </div>
    </UnifiedTranscriptFrame>
  );
}

export function FailedShell() {
  return (
    <UnifiedTranscriptFrame title="Verificar a duração">
      <UserTurn>Confira os arquivos locais e veja por que a exportação do roteiro falhou.</UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={calls.git} />
        <UnifiedToolRow call={calls.ls} />
        <UnifiedToolRow call={calls.search} defaultExpanded />
        <UnifiedToolRow call={calls.failedShell} defaultExpanded />
      </div>
      <AgentTurn>O script terminou com código 1. Falta a duração de `fala.txt`.</AgentTurn>
    </UnifiedTranscriptFrame>
  );
}

export function Outcomes() {
  return (
    <UnifiedTranscriptFrame title="Publicar o roteiro">
      <UserTurn>Publique o post 029, limpe a agenda local e exporte o roteiro.</UserTurn>
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.declined} />
          <PermissionReceipt permission={permissions.denied} paired />
        </div>
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.timedOut} />
          <PermissionReceipt permission={permissions.timeout} paired />
        </div>
        <UnifiedToolRow call={calls.canceled} />
      </div>
      <UserTurn>Verifique só a duração do áudio.</UserTurn>
      <div className="flex min-w-0 flex-col gap-2">
        <UnifiedToolRow call={calls.failedShell} />
        <AgentTurn>O script falhou porque o roteiro não informa a duração.</AgentTurn>
      </div>
    </UnifiedTranscriptFrame>
  );
}

export function SmartDisclosure() {
  return (
    <UnifiedTranscriptFrame title="Revisar as alterações">
      <UserTurn>
        Remova o cache, mova o arquivo e confira o ajuste no handler de permissões.
      </UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={calls.delete} />
        <UnifiedToolRow call={calls.move} />
        <UnifiedToolRow call={calls.edit} defaultExpanded />
      </div>
      <UserTurn>Leia a configuração de teste e salve a agenda.</UserTurn>
      <div className={rowStack}>
        <UnifiedToolRow call={calls.workspaceRead} />
        <div className="flex min-w-0 flex-col gap-0.5">
          <UnifiedToolRow call={calls.write} />
          <PermissionReceipt permission={permissions.manual} paired />
        </div>
      </div>
    </UnifiedTranscriptFrame>
  );
}

export default function UnifiedToolRowsPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "native-tools":
      return <NativeTools />;
    case "mcp-tools":
      return <McpTools />;
    case "failed-shell":
      return <FailedShell />;
    case "outcomes":
      return <Outcomes />;
    case "smart-disclosure":
      return <SmartDisclosure />;
    default:
      return <CrossHarness />;
  }
}
