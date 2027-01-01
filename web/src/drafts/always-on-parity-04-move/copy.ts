/** Words of the move of an always-on agent, in both languages. */
import type { DraftLocale } from "../always-on-parity-shared/locale";

export interface PlanItem {
  id: string;
  title: string;
  line: string;
}

export interface Blocker extends PlanItem {
  /** The place that ends the blocker. */
  link: string;
}

const en = {
  entry: "Move to another computer",
  title: "Move Assistant to another computer",
  moves: "Moves",
  movesItems: [
    { id: "memory", title: "Memory", line: "18 notes and 5 rules" },
    { id: "waits", title: "Follow-ups", line: "5 open" },
    { id: "schedules", title: "Schedules", line: "2, and what each one read last" },
    { id: "reports", title: "Reports", line: "12, and the day cards" },
    { id: "next", title: "Next check", line: "16:00, one time" },
    { id: "used", title: "Used today", line: "$2.35 of $6.00, and it counts there" },
  ] as readonly PlanItem[],
  connect: "Connect again",
  connectItems: [
    { id: "gmail", title: "Gmail", line: "Sign in there" },
    { id: "sentry", title: "SENTRY_TOKEN", line: "Save this secret there" },
  ] as readonly PlanItem[],
  stays: "Stays",
  staysItems: [
    "This conversation, which you can still read here",
    "Approvals of scripts and tools, and permissions for desktop apps",
    "1 webhook address. The schedule gets a new address there.",
  ],
  finish: "Must finish first",
  nothing: "Nothing",
  blockers: [
    {
      id: "approval",
      title: "1 approval waits for you",
      line: "Replace the old plan names in 214 saved invoices",
      link: "Open approval",
    },
    {
      id: "goal",
      title: "1 goal is active",
      line: "Rewrite the checkout copy for the new plans in four languages",
      link: "Open goal",
    },
    {
      id: "message",
      title: "1 message waits in the queue",
      line: "“Also compare the December prices”",
      link: "Open message",
    },
    {
      id: "files",
      title: "3 files are not pushed",
      line: "Show the tax line before the payment step",
      link: "Open changes",
    },
  ] as readonly Blocker[],
  move: (target: string) => `Move to ${target}`,
  checkAgain: "Check again",
  cancel: "Cancel",
  close: "Close",
  stops: "Assistant stops here before it starts there.",
  blockedHint: "Nothing moves until this list is empty.",
  definition: (target: string) => `${target} has a different Assistant`,
  definitionBody: (target: string) =>
    `The two agents have the same name and different instructions. Make them equal, or rename the one on ${target}.`,
  moving: (target: string) => `Moving to ${target}`,
  failed: (target: string) => `The move to ${target} failed`,
  steps: (target: string) => ["Pausing", "Copying", "Confirming", `Starting on ${target}`],
  copied: "31 of 48 MB",
  copyFailed: (target: string) => `The connection to ${target} ended at 31 of 48 MB.`,
  back: "Assistant is active here again, with its schedules. Nothing changed.",
  keepsGoing: "You can close this. The move continues.",
  committed: "The move is confirmed. Only the other computer can finish it now.",
  cancelMove: "Cancel move",
  tryAgain: "Try again",
  asking: "Asking again",
  movingRow: (target: string) =>
    `Assistant moves to ${target}. You can write again after the move.`,
  show: "Show the move",
  moved: (target: string) => `Assistant moved to ${target}`,
  movedLine: "Connect Gmail and SENTRY_TOKEN again there.",
  openThere: "Open there",
  stopped: "Assistant is stopped",
  stoppedBadge: "Stopped",
  noAnswer: (target: string) => `${target} did not answer yet.`,
  lostLine: (target: string) => `${target} is not in your account any more.`,
  restore: "Restore here",
  prepared: "Assistant is stopped here",
  preparedLine: (source: string) =>
    `Its copy arrived, but ${source} left your account before the move ended.`,
  restoreTitle: "Restore Assistant here?",
  restoreBody: (other: string) =>
    `Use this only if ${other} will not return. If it connects again, its copy stops.`,
  copyDate: "Date of this copy",
  copyDateValue: "January 4, 15:41",
  notInCopy: "Not in this copy",
  notInCopyValue: (other: string) => `Work that Assistant did on ${other} after that time`,
  elsewhere: (place: string) => `Assistant is on ${place} now`,
  elsewhereBody: (other: string, place: string) =>
    `It moved again, from ${other} to ${place}. You cannot restore it here.`,
  refusals: {
    offline: "workstation is offline. Last seen 3 hours ago.",
    version: "Update gpu-vm to move agents there. It runs 0.8.17.",
    off: "old-nuc is turned off in Settings, Computers.",
  },
};

export type MoveCopy = typeof en;

const pt: MoveCopy = {
  entry: "Mover para outro computador",
  title: "Mover Assistant para outro computador",
  moves: "Vai junto",
  movesItems: [
    { id: "memory", title: "Memória", line: "18 notas e 5 regras" },
    { id: "waits", title: "Acompanhamentos", line: "5 abertos" },
    { id: "schedules", title: "Agendamentos", line: "2, com o que cada um leu por último" },
    { id: "reports", title: "Relatórios", line: "12 e os cartões do dia" },
    { id: "next", title: "Próxima verificação", line: "16:00, uma vez" },
    { id: "used", title: "Usado hoje", line: "US$ 2,35 de US$ 6,00, e conta lá também" },
  ],
  connect: "Conectar de novo",
  connectItems: [
    { id: "gmail", title: "Gmail", line: "Entre na conta lá" },
    { id: "sentry", title: "SENTRY_TOKEN", line: "Salve este segredo lá" },
  ],
  stays: "Fica aqui",
  staysItems: [
    "Esta conversa, que você ainda pode ler aqui",
    "Aprovações de scripts e ferramentas, e permissões de apps do computador",
    "1 endereço de webhook. O agendamento recebe um endereço novo lá.",
  ],
  finish: "Terminar antes",
  nothing: "Nada",
  blockers: [
    {
      id: "approval",
      title: "1 aprovação espera por você",
      line: "Trocar os nomes antigos dos planos em 214 faturas salvas",
      link: "Abrir aprovação",
    },
    {
      id: "goal",
      title: "1 meta está ativa",
      line: "Reescrever o texto do checkout para os novos planos em quatro idiomas",
      link: "Abrir meta",
    },
    {
      id: "message",
      title: "1 mensagem espera na fila",
      line: "“Compare também os preços de dezembro”",
      link: "Abrir mensagem",
    },
    {
      id: "files",
      title: "3 arquivos sem push",
      line: "Show the tax line before the payment step",
      link: "Abrir mudanças",
    },
  ],
  move: target => `Mover para ${target}`,
  checkAgain: "Verificar de novo",
  cancel: "Cancelar",
  close: "Fechar",
  stops: "Assistant para aqui antes de começar lá.",
  blockedHint: "Nada é movido até esta lista ficar vazia.",
  definition: target => `${target} tem outro Assistant`,
  definitionBody: target =>
    `Os dois agentes têm o mesmo nome e instruções diferentes. Deixe os dois iguais ou renomeie o de ${target}.`,
  moving: target => `Movendo para ${target}`,
  failed: target => `A mudança para ${target} falhou`,
  steps: target => ["Pausando", "Copiando", "Confirmando", `Iniciando em ${target}`],
  copied: "31 de 48 MB",
  copyFailed: target => `A conexão com ${target} terminou em 31 de 48 MB.`,
  back: "Assistant está ativo aqui de novo, com os agendamentos. Nada mudou.",
  keepsGoing: "Você pode fechar. A mudança continua.",
  committed: "A mudança está confirmada. Agora só o outro computador pode terminar.",
  cancelMove: "Cancelar mudança",
  tryAgain: "Tentar de novo",
  asking: "Perguntando de novo",
  movingRow: target =>
    `Assistant vai para ${target}. Você pode escrever de novo depois da mudança.`,
  show: "Ver a mudança",
  moved: target => `Assistant foi movido para ${target}`,
  movedLine: "Conecte Gmail e SENTRY_TOKEN de novo lá.",
  openThere: "Abrir lá",
  stopped: "Assistant está parado",
  stoppedBadge: "Parado",
  noAnswer: target => `${target} ainda não respondeu.`,
  lostLine: target => `${target} não está mais na sua conta.`,
  restore: "Restaurar aqui",
  prepared: "Assistant está parado aqui",
  preparedLine: source =>
    `A cópia chegou, mas ${source} saiu da sua conta antes do fim da mudança.`,
  restoreTitle: "Restaurar Assistant aqui?",
  restoreBody: other =>
    `Use isto só se ${other} não voltar. Se ele se conectar de novo, a cópia dele para.`,
  copyDate: "Data desta cópia",
  copyDateValue: "4 de janeiro, 15:41",
  notInCopy: "Fora desta cópia",
  notInCopyValue: other => `O trabalho que Assistant fez em ${other} depois desse horário`,
  elsewhere: place => `Assistant está em ${place} agora`,
  elsewhereBody: (other, place) =>
    `Ele foi movido de novo, de ${other} para ${place}. Você não pode restaurar aqui.`,
  refusals: {
    offline: "workstation está offline. Visto há 3 horas.",
    version: "Atualize gpu-vm para mover agentes para lá. Ele usa a 0.8.17.",
    off: "old-nuc está desligado em Configurações, Computadores.",
  },
};

export const MOVE_COPY: Record<DraftLocale, MoveCopy> = { en, "pt-BR": pt };
