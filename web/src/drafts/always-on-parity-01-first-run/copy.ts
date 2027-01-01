/** The first task catalog and the words around it, in both languages. */
import type { DraftLocale } from "../always-on-parity-shared/locale";

export type GoalId = "project" | "work" | "messages";

export interface FirstTask {
  id: string;
  title: string;
  line: string;
  /** Project tasks read tracked files. The others read only what the person pastes. */
  reads: "project" | "text";
}

const en = {
  question: "What do you want help with first?",
  intro: "An agent does one small task now and shows the result here. It changes nothing.",
  skip: "Skip",
  goals: {
    project: { title: "Understand a project", line: "Read the files and explain them" },
    work: { title: "Organize my work", line: "Turn loose text into clear points" },
    messages: { title: "Follow messages", line: "Answer faster and miss no question" },
  } satisfies Record<GoalId, { title: string; line: string }>,
  tasks: {
    project: [
      {
        id: "overview",
        title: "Explain this project",
        line: "What it does, how it is organized and where to start",
        reads: "project",
      },
      {
        id: "next",
        title: "Suggest the next steps",
        line: "Three useful things to do next, each with its reason",
        reads: "project",
      },
      {
        id: "notes",
        title: "List the open notes in the code",
        line: "Each TODO and FIXME, grouped by topic",
        reads: "project",
      },
    ],
    work: [
      {
        id: "plan",
        title: "Turn a text into a plan",
        line: "Steps in order, with what each one needs",
        reads: "text",
      },
      {
        id: "summary",
        title: "Summarize a text",
        line: "The main points in less than one page",
        reads: "text",
      },
      {
        id: "open",
        title: "List the open points",
        line: "What is not decided yet, and who decides it",
        reads: "text",
      },
    ],
    messages: [
      {
        id: "reply",
        title: "Draft a reply",
        line: "A clear answer that you can edit and send",
        reads: "text",
      },
      {
        id: "message",
        title: "Summarize a message",
        line: "What the person wants from you, and until when",
        reads: "text",
      },
      {
        id: "questions",
        title: "Find questions without an answer",
        line: "Each open question in a conversation",
        reads: "text",
      },
    ],
  } satisfies Record<GoalId, readonly FirstTask[]>,
  readsProject: "Reads project files",
  readsText: "Reads the text that you paste",
  homeFolder: "You are in your home folder, so no task reads your files.",
  addProject: "Add a project",
  back: "All tasks",
  rowReads: "Reads",
  rowProvider: "Runs with",
  rowLimit: "Time",
  scopeProject: "The files of storefront that Git tracks. Nothing outside this folder.",
  scopeText: "Only the text below. It cannot open any file.",
  limit: "3 minutes at most",
  cost: "This run uses your provider credits. It cannot change anything.",
  paste: "Paste the text here",
  pasteLabel: "Text",
  pasted:
    "Meeting, Thursday\n\nLaunch the new plans on the 18th. Bruno finishes the checkout copy. We still need the tax table for Portugal. Marta wants the yearly discount in the first email, Lucas is not sure. Support needs one page with the answers before the launch. Somebody has to check the old coupons.",
  count: (used: string) => `${used} of 20,000 characters. The text is not saved.`,
  run: "Run",
  noReadOnly: "Gemini cannot run in read-only mode, so this task cannot start with it.",
  useClaude: "Use Claude · Opus 5.6",
  running: "Reading storefront",
  runningText: "Reading your text",
  runningHint: "You can leave this page. The result stays here.",
  cancel: "Cancel",
  finished: "48 seconds · No file changed",
  session: "Continue in a session",
  routine: "Make it a routine",
  another: "Try another task",
  failedTitle: "The task did not finish",
  failedBody:
    "Claude refused the sign-in of this computer. Sign in again, and then run the task one more time.",
  signIn: "Sign in to Claude",
  again: "Try again",
  interruptedTitle: "The task was interrupted",
  interruptedBody:
    "CompozyOS restarted during the run. It does not start again by itself, because a run uses your credits.",
  emptyTitle: "No agent work yet in storefront",
  emptyBody: "Start a session with an agent, run a Loop, or set up an always-on agent.",
  startSession: "Start a session",
  runLoop: "Run a Loop",
  alwaysOn: "Set up an always-on agent",
  result: `**storefront** is an online store. It shows a catalog, keeps a cart and takes payments in four currencies.

#### How it is organized

- \`apps/web\` has the pages that customers see. Start with \`apps/web/routes/checkout\`.
- \`packages/cart\` has the prices, the discounts and the taxes. Most of the tests are here.
- \`packages/payments\` speaks with the two payment companies. Each one has its own adapter.
- \`scripts\` has the imports from the old store. Nothing in the app uses them.

#### Where to be careful

- The tax table for Portugal is empty. Orders from Portugal have a tax of zero.
- Two files calculate the yearly discount, and they round in different ways.

#### A good place to start

Read \`packages/cart/README.md\`, and then open the checkout page. These two explain most of the project.`,
};

export type FirstRunCopy = typeof en;

const pt: FirstRunCopy = {
  question: "Com o que você quer ajuda primeiro?",
  intro: "Um agente faz uma tarefa pequena agora e mostra o resultado aqui. Ele não altera nada.",
  skip: "Pular",
  goals: {
    project: { title: "Entender um projeto", line: "Ler os arquivos e explicar" },
    work: { title: "Organizar meu trabalho", line: "Transformar texto solto em pontos claros" },
    messages: {
      title: "Acompanhar mensagens",
      line: "Responder mais rápido, sem perder perguntas",
    },
  },
  tasks: {
    project: [
      {
        id: "overview",
        title: "Explicar este projeto",
        line: "O que ele faz, como está organizado e por onde começar",
        reads: "project",
      },
      {
        id: "next",
        title: "Sugerir os próximos passos",
        line: "Três coisas úteis para fazer agora, cada uma com o motivo",
        reads: "project",
      },
      {
        id: "notes",
        title: "Listar as notas abertas no código",
        line: "Cada TODO e FIXME, por assunto",
        reads: "project",
      },
    ],
    work: [
      {
        id: "plan",
        title: "Transformar um texto em plano",
        line: "Passos em ordem, com o que cada um precisa",
        reads: "text",
      },
      {
        id: "summary",
        title: "Resumir um texto",
        line: "Os pontos principais em menos de uma página",
        reads: "text",
      },
      {
        id: "open",
        title: "Listar os pontos em aberto",
        line: "O que ainda não foi decidido e quem decide",
        reads: "text",
      },
    ],
    messages: [
      {
        id: "reply",
        title: "Escrever uma resposta",
        line: "Um texto claro que você pode editar e enviar",
        reads: "text",
      },
      {
        id: "message",
        title: "Resumir uma mensagem",
        line: "O que a pessoa quer de você, e até quando",
        reads: "text",
      },
      {
        id: "questions",
        title: "Encontrar perguntas sem resposta",
        line: "Cada pergunta em aberto de uma conversa",
        reads: "text",
      },
    ],
  },
  readsProject: "Lê arquivos do projeto",
  readsText: "Lê o texto que você cola",
  homeFolder: "Você está na sua pasta pessoal, então nenhuma tarefa lê seus arquivos.",
  addProject: "Adicionar um projeto",
  back: "Todas as tarefas",
  rowReads: "Lê",
  rowProvider: "Executa com",
  rowLimit: "Tempo",
  scopeProject: "Os arquivos de storefront que o Git acompanha. Nada fora desta pasta.",
  scopeText: "Somente o texto abaixo. Ele não pode abrir nenhum arquivo.",
  limit: "3 minutos no máximo",
  cost: "Esta execução usa os créditos do seu provedor. Ela não pode alterar nada.",
  paste: "Cole o texto aqui",
  pasteLabel: "Texto",
  pasted:
    "Reunião, quinta-feira\n\nLançar os novos planos no dia 18. Bruno termina o texto do checkout. Ainda falta a tabela de impostos de Portugal. Marta quer o desconto anual no primeiro e-mail, Lucas não tem certeza. O suporte precisa de uma página com as respostas antes do lançamento. Alguém precisa conferir os cupons antigos.",
  count: used => `${used} de 20.000 caracteres. O texto não é salvo.`,
  run: "Executar",
  noReadOnly:
    "O Gemini não funciona em modo somente leitura, então esta tarefa não pode começar com ele.",
  useClaude: "Usar Claude · Opus 5.6",
  running: "Lendo storefront",
  runningText: "Lendo seu texto",
  runningHint: "Você pode sair desta página. O resultado fica aqui.",
  cancel: "Cancelar",
  finished: "48 segundos · Nenhum arquivo alterado",
  session: "Continuar em uma sessão",
  routine: "Transformar em rotina",
  another: "Tentar outra tarefa",
  failedTitle: "A tarefa não terminou",
  failedBody:
    "O Claude recusou o login deste computador. Entre de novo e depois execute a tarefa mais uma vez.",
  signIn: "Entrar no Claude",
  again: "Tentar de novo",
  interruptedTitle: "A tarefa foi interrompida",
  interruptedBody:
    "O CompozyOS reiniciou durante a execução. Ela não recomeça sozinha, porque usa seus créditos.",
  emptyTitle: "Nenhum trabalho de agente ainda em storefront",
  emptyBody: "Inicie uma sessão com um agente, execute um Loop ou configure um agente always-on.",
  startSession: "Iniciar uma sessão",
  runLoop: "Executar um Loop",
  alwaysOn: "Configurar um agente always-on",
  result: `**storefront** é uma loja on-line. Ela mostra um catálogo, guarda um carrinho e recebe pagamentos em quatro moedas.

#### Como está organizado

- \`apps/web\` tem as páginas que os clientes veem. Comece por \`apps/web/routes/checkout\`.
- \`packages/cart\` tem os preços, os descontos e os impostos. A maioria dos testes está aqui.
- \`packages/payments\` fala com as duas empresas de pagamento. Cada uma tem seu adaptador.
- \`scripts\` tem as importações da loja antiga. Nada no app usa esses arquivos.

#### Onde ter cuidado

- A tabela de impostos de Portugal está vazia. Pedidos de Portugal têm imposto zero.
- Dois arquivos calculam o desconto anual, e eles arredondam de formas diferentes.

#### Um bom começo

Leia \`packages/cart/README.md\` e depois abra a página do checkout. Os dois explicam a maior parte do projeto.`,
};

export const FIRST_RUN_COPY: Record<DraftLocale, FirstRunCopy> = { en, "pt-BR": pt };
