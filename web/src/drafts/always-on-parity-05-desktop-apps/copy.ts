/** Words of the desktop apps draft, in both languages. */
import type { DraftLocale } from "../always-on-parity-shared/locale";

/** Why CompozyOS never permits an app. */
export type Refusal = "terminal" | "browser" | "passwords" | "settings" | "self";
export type Access = "read" | "control";

const en = {
  title: "Desktop apps",
  enable: "Let agents use desktop apps",
  enableLine:
    "Each agent gets only the apps that you permit below. It stops when you use the mouse or the keyboard, and waits for three quiet seconds.",
  accessibility: "Accessibility",
  accessibilityLine: "To read windows and act in them",
  accessibilityMissing:
    "macOS does not allow CompozyOS yet. No agent can use an app until you allow it.",
  recording: "Screen Recording",
  recordingLine: "To take a picture of a window when an agent needs one",
  allowed: "Allowed",
  missing: "Missing",
  openSettings: "Open system settings",
  requiredTitle: "Open the CompozyOS desktop app on MacBook Pro",
  requiredBody: "Agents can use other apps only while it is open. Until then, they do nothing.",
  updateTitle: "Update the CompozyOS desktop app",
  updateBody: "Version 0.8.19 cannot work with other apps.",
  update: "Update",
  stoppedTitle: "The control of desktop apps stopped",
  stoppedBody:
    "No action is repeated. It starts again at the next action of an agent. If it stops again, turn the switch off and on.",
  apps: "Apps for each agent",
  appsLine:
    "Read sees the windows of an app. Control also types, presses buttons and opens the app.",
  appsOff: "These permissions stay, but no agent can use them while the switch is off.",
  add: "Add an app",
  addFor: (agent: string) => `Add an app for ${agent}`,
  access: (app: string) => `Access to ${app}`,
  accessNames: { read: "Read", control: "Control" } satisfies Record<Access, string>,
  remove: (app: string) => `Remove ${app}`,
  inUse: "In use now",
  waits: "Waits for you",
  emptyTitle: "No agent can use an app yet",
  emptyBody: "Choose an agent, and then the apps that it can read or control.",
  addTitle: "Add an app",
  agent: "Agent",
  agentIn: (agent: string, project: string) => `${agent} in ${project}`,
  search: "Search installed apps",
  addOne: "Add",
  addNamed: (app: string) => `Add ${app}`,
  refused: "Not available to agents",
  refusals: {
    terminal: "A terminal can run any command",
    browser: "Agents have their own browser in CompozyOS",
    passwords: "It holds your passwords",
    settings: "It can change the protection of this computer",
    self: "An agent cannot change its own limits",
  } satisfies Record<Refusal, string>,
  noMatch: (query: string) => `No installed app has the name “${query}”.`,
  dialogHint: "A new app starts with Read. Changes apply at once.",
  done: "Done",
  strip: (agent: string, app: string) => [agent, " controls ", app] as const,
  stripWaits: (agent: string) => [agent, " waits while you use this computer", ""] as const,
  stop: "Stop",
  stripLabel: "An agent uses a desktop app",
  searchSettings: "Search settings",
  noSettings: (query: string) => `No settings match “${query}”`,
};

export type DesktopAppsCopy = typeof en;

const pt: DesktopAppsCopy = {
  title: "Apps do computador",
  enable: "Permitir que agentes usem apps do computador",
  enableLine:
    "Cada agente usa somente os apps que você permitir abaixo. Ele para quando você usa o mouse ou o teclado, e espera três segundos sem uso.",
  accessibility: "Acessibilidade",
  accessibilityLine: "Para ler janelas e agir nelas",
  accessibilityMissing:
    "O macOS ainda não permite o CompozyOS. Nenhum agente pode usar um app até você permitir.",
  recording: "Gravação de Tela",
  recordingLine: "Para tirar uma imagem de uma janela quando um agente precisa",
  allowed: "Permitido",
  missing: "Falta permitir",
  openSettings: "Abrir ajustes do sistema",
  requiredTitle: "Abra o app do CompozyOS no MacBook Pro",
  requiredBody:
    "Os agentes só podem usar outros apps enquanto ele está aberto. Até lá, eles não fazem nada.",
  updateTitle: "Atualize o app do CompozyOS",
  updateBody: "A versão 0.8.19 não funciona com outros apps.",
  update: "Atualizar",
  stoppedTitle: "O controle dos apps do computador parou",
  stoppedBody:
    "Nenhuma ação é repetida. Ele inicia de novo na próxima ação de um agente. Se parar outra vez, desligue e ligue o controle acima.",
  apps: "Apps de cada agente",
  appsLine:
    "Ler mostra as janelas de um app ao agente. Controlar também digita, aperta botões e abre o app.",
  appsOff:
    "Estas permissões continuam salvas, mas nenhum agente pode usá-las enquanto tudo está desligado.",
  add: "Adicionar app",
  addFor: agent => `Adicionar app para ${agent}`,
  access: app => `Acesso a ${app}`,
  accessNames: { read: "Ler", control: "Controlar" },
  remove: app => `Remover ${app}`,
  inUse: "Em uso agora",
  waits: "Espera você",
  emptyTitle: "Nenhum agente pode usar um app ainda",
  emptyBody: "Escolha um agente e depois os apps que ele pode ler ou controlar.",
  addTitle: "Adicionar app",
  agent: "Agente",
  agentIn: (agent, project) => `${agent} em ${project}`,
  search: "Buscar apps instalados",
  addOne: "Adicionar",
  addNamed: app => `Adicionar ${app}`,
  refused: "Indisponíveis para agentes",
  refusals: {
    terminal: "Um terminal pode executar qualquer comando",
    browser: "Os agentes têm um navegador próprio no CompozyOS",
    passwords: "Ele guarda suas senhas",
    settings: "Ele pode mudar a proteção deste computador",
    self: "Um agente não pode mudar os próprios limites",
  },
  noMatch: query => `Nenhum app instalado tem o nome “${query}”.`,
  dialogHint: "Um app novo começa com Ler. As mudanças valem na hora.",
  done: "Concluir",
  strip: (agent, app) => [agent, " controla ", app] as const,
  stripWaits: agent => [agent, " espera enquanto você usa o computador", ""] as const,
  stop: "Parar",
  stripLabel: "Um agente usa um app do computador",
  searchSettings: "Buscar ajustes",
  noSettings: query => `Nenhum ajuste corresponde a “${query}”`,
};

export const DESKTOP_APPS_COPY: Record<DraftLocale, DesktopAppsCopy> = { en, "pt-BR": pt };
