/** Words of the desktop apps draft, in both languages. */
import type { DraftLocale } from "../always-on-parity-shared/locale";

/** The agent, the words between, and the app of the activity strip. */
type StripText = readonly [agent: string, words: string, app: string];

/** Why CompozyOS never permits an app. */
export type Refusal =
  | "terminal"
  | "browser"
  | "password_manager"
  | "system_settings"
  | "compozy"
  | "invalid_app";
/** macOS gives each one apart, and an agent needs the three. */
export type Permission = "accessibility" | "screen_recording" | "input_monitoring";
export type Access = "read" | "control";

const en = {
  title: "Desktop apps",
  enable: "Let agents use desktop apps",
  enableLine:
    "Each agent gets only the apps that you permit below. It stops when you use the mouse or the keyboard, and waits for three quiet seconds.",
  permissions: {
    accessibility: { name: "Accessibility", line: "To read windows and act in them" },
    screen_recording: {
      name: "Screen Recording",
      line: "To see a window, and to check its title before each action",
    },
    input_monitoring: {
      name: "Input Monitoring",
      line: "To stop when you use the mouse or the keyboard",
    },
  } satisfies Record<Permission, { name: string; line: string }>,
  permissionMissing:
    "macOS does not allow CompozyOS yet. No agent can use an app until you allow it.",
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
  stoppedByYou: (agent: string) => `Stopped. Send ${agent} a message to continue.`,
  openAgent: (agent: string) => `Open ${agent}`,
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
    terminal: "It can run any command",
    browser: "Agents have their own browser in CompozyOS",
    password_manager: "It holds your passwords",
    system_settings: "It can change the protection of this computer",
    compozy: "An agent cannot change its own limits",
    invalid_app: "CompozyOS cannot identify this app",
  } satisfies Record<Refusal, string>,
  noMatch: (query: string) => `No installed app has the name “${query}”.`,
  dialogHint: "A new app starts with Read. Changes apply at once.",
  done: "Done",
  strip: (agent: string, app: string): StripText => [agent, " controls ", app],
  stripWaits: (agent: string): StripText => [agent, " waits while you use this computer", ""],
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
  permissions: {
    accessibility: { name: "Acessibilidade", line: "Para ler janelas e agir nelas" },
    screen_recording: {
      name: "Gravação de Tela",
      line: "Para ver uma janela e conferir o título dela antes de cada ação",
    },
    input_monitoring: {
      name: "Monitoramento de Entrada",
      line: "Para parar quando você usa o mouse ou o teclado",
    },
  },
  permissionMissing:
    "O macOS ainda não permite o CompozyOS. Nenhum agente pode usar um app até você permitir.",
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
  stoppedByYou: agent => `Parado. Envie uma mensagem para ${agent} continuar.`,
  openAgent: agent => `Abrir ${agent}`,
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
    terminal: "Ele pode executar qualquer comando",
    browser: "Os agentes têm um navegador próprio no CompozyOS",
    password_manager: "Ele guarda suas senhas",
    system_settings: "Ele pode mudar a proteção deste computador",
    compozy: "Um agente não pode mudar os próprios limites",
    invalid_app: "O CompozyOS não consegue identificar este app",
  },
  noMatch: query => `Nenhum app instalado tem o nome “${query}”.`,
  dialogHint: "Um app novo começa com Ler. As mudanças valem na hora.",
  done: "Concluir",
  strip: (agent, app) => [agent, " controla ", app],
  stripWaits: agent => [agent, " espera enquanto você usa o computador", ""],
  stop: "Parar",
  stripLabel: "Um agente usa um app do computador",
  searchSettings: "Buscar ajustes",
  noSettings: query => `Nenhum ajuste corresponde a “${query}”`,
};

export const DESKTOP_APPS_COPY: Record<DraftLocale, DesktopAppsCopy> = { en, "pt-BR": pt };
