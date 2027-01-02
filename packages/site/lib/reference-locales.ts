import descriptions from "../content/reference-pt-BR/description.json";
import summaries from "../content/reference-pt-BR/summary.json";
import type { SdkReference } from "./sdk-reference-model";

const desktopAppsLabel = "Apps do computador";

// Keep the contract's tag names as page slugs and client identifiers.
const labels: Record<string, string> = {
  account: "Conta",
  agent: "Agente",
  agents: "Agentes",
  "app-tokens": "Tokens de aplicativo",
  automation: "Automações",
  cases: "Casos",
  "cmd-palette": "Paleta de comandos",
  computers: "Computadores",
  credentials: "Credenciais",
  "Desktop apps": desktopAppsLabel,
  "desktop-apps": desktopAppsLabel,
  diagnostics: "Diagnósticos",
  extensions: "Extensões",
  filesystem: "Sistema de arquivos",
  hooks: "Hooks",
  ingress: "Conexões de entrada",
  logs: "Logs",
  loops: "Loops",
  marketplace: "Marketplace",
  "migration-notices": "Avisos de migração",
  notifications: "Notificações",
  observe: "Observabilidade",
  onboarding: "Primeiros passos",
  openai: "OpenAI",
  profiles: "Perfis",
  providers: "Provedores",
  remote: "Acesso remoto",
  resources: "Recursos",
  roles: "Funções",
  scheduler: "Agendador",
  sessions: "Sessões",
  settings: "Configurações",
  skills: "Skills",
  support: "Suporte",
  tools: "Ferramentas",
  toolsets: "Conjuntos de ferramentas",
  vault: "Cofre",
  workspaces: "Projetos",
  worktrees: "Worktrees",
  voice: "Voz",
  "session-organization": "Organização de sessões",
  "session-prompts": "Prompts de sessão",
  "session-history": "Histórico da sessão",
  "session-lineage": "Hierarquia de sessões",
  "session-processes": "Processos de sessão",
  "session-moves": "Transferências de sessão",
  "session-components": "Componentes de sessão",
  "session-tools": "Ferramentas da sessão",
  Workspace: "Projeto",
  "Tools & automation": "Ferramentas e automação",
  Observation: "Observabilidade",
  Operations: "Operações",
  More: "Mais",
};

function translated(table: Record<string, string>, value: string): string {
  if (!value) return value;
  if (!Object.hasOwn(table, value))
    throw new Error(`Add the pt-BR reference translation for "${value}".`);
  return table[value]!;
}

export function referenceLabel(slug: string): string {
  return translated(labels, slug);
}

// Run on a private copy. Examples, identifiers, user data and schema defaults are not prose.
export function portugueseDocument<T>(source: T): T {
  const document = structuredClone(source);
  function translate(node: unknown) {
    if (!node || typeof node !== "object") return;
    for (const [key, value] of Object.entries(node)) {
      if (["example", "examples", "enum", "const", "default"].includes(key) || key.startsWith("x-"))
        continue;
      if (typeof value === "string" && (key === "summary" || key === "description")) {
        Object.assign(node, {
          [key]: translated(key === "summary" ? summaries : descriptions, value),
        });
      } else {
        translate(value);
      }
    }
  }
  translate(document);
  return document;
}

// Reuse the parsed client signatures and sample code in both languages.
export function portugueseSdk(reference: SdkReference): SdkReference {
  return {
    ...reference,
    resources: reference.resources.map(resource => ({
      ...resource,
      title: referenceLabel(resource.slug),
      ops: resource.ops.map(method => ({
        ...method,
        summary: translated(summaries, method.summary),
        params: method.params.map(field => ({
          ...field,
          description: translated(descriptions, field.description),
        })),
      })),
    })),
  };
}
