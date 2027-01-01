/** What was said in the Assistant's main conversation. */
import type { DraftLocale } from "./locale";

const en = {
  hello: "Every weekday, give me a short brief before I start. Also watch my inbox and calendar.",
  helloAnswer:
    "Done. The **morning brief** runs at 08:30 on weekdays. I check your inbox and calendar every 30 minutes.\n\nAll that I find goes into one card for each day. I notify you only when something new needs you.",
  ask: "Did Ana approve the purchase order?",
  answer:
    "Not yet. She answered at 14:12 with “Got it, thanks”, and that is not an approval. I still wait for it, and I will remind her at 17:00. The discount ends at 18:00.",
  goal: "/goal Rewrite the checkout copy for the new plans in four languages",
  goalAnswer:
    "I started the goal in its own conversation. We can continue here. I tell you when it ends or needs you.",
};

const pt: typeof en = {
  hello:
    "Em cada dia útil, quero um resumo curto antes de começar. Acompanhe também meu e-mail e minha agenda.",
  helloAnswer:
    "Pronto. O **resumo da manhã** é executado às 08:30 nos dias úteis. Eu verifico seu e-mail e sua agenda a cada 30 minutos.\n\nTudo o que eu encontro vai para um cartão por dia. Eu só aviso quando algo novo precisa de você.",
  ask: "A Ana aprovou o pedido de compra?",
  answer:
    "Ainda não. Ela respondeu às 14:12 com “Recebi, obrigada”, e isso não é uma aprovação. Eu continuo à espera e vou lembrar a Ana às 17:00. O desconto termina às 18:00.",
  goal: "/goal Reescrever o texto do checkout para os novos planos em quatro idiomas",
  goalAnswer:
    "Eu comecei a meta em uma conversa própria. Podemos continuar aqui. Eu aviso quando ela terminar ou precisar de você.",
};

export const TALK: Record<DraftLocale, typeof en> = { en, "pt-BR": pt };
