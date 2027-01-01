/** What the Assistant waits for, in both languages. */
import type { DraftLocale } from "./locale";

export type Expects = "approval" | "reply" | "file";

export interface Wait {
  id: string;
  title: string;
  expects: Expects;
  person: string;
  due: string;
  /** What arrived and did not close the wait. */
  answer?: { line: string; at: string; refused?: boolean };
}

const en: readonly Wait[] = [
  {
    id: "order",
    title: "Purchase order 1182 for the design tools",
    expects: "approval",
    person: "Ana Ribeiro",
    due: "today, 18:00",
    answer: { line: "Ana wrote “Got it, thanks”. This is not an approval.", at: "14:12" },
  },
  {
    id: "renewal",
    title: "Renewal price for the Northwind account, second proposal with the yearly discount",
    expects: "approval",
    person: "Marta Lindqvist",
    due: "Jan 6",
    answer: {
      line: "Marta wrote “I cannot approve this price”.",
      at: "11:47",
      refused: true,
    },
  },
  {
    id: "lease",
    title: "Signed lease for the studio",
    expects: "file",
    person: "Bruno Tavares",
    due: "Jan 8",
  },
  {
    id: "translation",
    title: "German text for the payment step",
    expects: "approval",
    person: "Jonas Keller",
    due: "Jan 5",
    answer: {
      line: "Jonas answered, but this connection does not give the text of the answer.",
      at: "13:05",
    },
  },
  {
    id: "banner",
    title: "New banner for the winter sale",
    expects: "approval",
    person: "Ana Ribeiro",
    due: "Jan 7",
    answer: {
      line: "Ana wrote “Approved”. Two approvals wait in this thread, and the answer names none.",
      at: "15:21",
    },
  },
  {
    id: "interview",
    title: "Time for the interview with Clara",
    expects: "reply",
    person: "Clara Nunes",
    due: "Jan 5",
  },
];

const pt: readonly Wait[] = [
  {
    ...en[0]!,
    title: "Pedido de compra 1182 das ferramentas de design",
    due: "hoje, 18:00",
    answer: { line: "Ana escreveu “Recebi, obrigada”. Isto não é uma aprovação.", at: "14:12" },
  },
  {
    ...en[1]!,
    title: "Preço da renovação da conta Northwind, segunda proposta com o desconto anual",
    due: "6 de jan.",
    answer: { line: "Marta escreveu “Não posso aprovar este preço”.", at: "11:47", refused: true },
  },
  { ...en[2]!, title: "Contrato assinado do estúdio", due: "8 de jan." },
  {
    ...en[3]!,
    title: "Texto em alemão da etapa de pagamento",
    due: "5 de jan.",
    answer: {
      line: "Jonas respondeu, mas esta conexão não fornece o texto da resposta.",
      at: "13:05",
    },
  },
  {
    ...en[4]!,
    title: "Novo banner da promoção de inverno",
    due: "7 de jan.",
    answer: {
      line: "Ana escreveu “Aprovado”. Duas aprovações esperam nesta conversa, e a resposta não cita nenhuma.",
      at: "15:21",
    },
  },
  { ...en[5]!, title: "Horário da entrevista com Clara", due: "5 de jan." },
];

export const WAITS: Record<DraftLocale, readonly Wait[]> = { en, "pt-BR": pt };
