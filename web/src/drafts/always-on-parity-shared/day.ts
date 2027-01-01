/** The day card of Monday, 4 January, in both languages: what each run of each schedule left. */
import type { DraftLocale } from "./locale";

export interface DayItem {
  id: string;
  text: string;
  /** One more fact the person needs to act, without the text growing. */
  note?: string;
}

export interface DayGroup {
  id: string;
  schedule: string;
  /** When this schedule last ran today. */
  ranAt: string;
  fresh: readonly DayItem[];
  pending: readonly DayItem[];
  done: readonly DayItem[];
}

export interface DayRun {
  at: string;
  schedule: string;
  result: string;
  incomplete?: boolean;
}

export interface DayCardData {
  title: string;
  groups: readonly DayGroup[];
  runs: readonly DayRun[];
}

const EN: DayCardData = {
  title: "Monday, January 4",
  groups: [
    {
      id: "brief",
      schedule: "Morning brief",
      ranAt: "08:30",
      fresh: [],
      pending: [
        {
          id: "order",
          text: "Ana has not approved purchase order 1182 for the design tools",
          note: "The discount ends today at 18:00",
        },
        { id: "copy", text: "Review the checkout copy that Bruno sent on Thursday" },
      ],
      done: [
        { id: "invoice", text: "Send the December invoice to Northwind" },
        { id: "room", text: "Confirm the room for Wednesday" },
        { id: "domain", text: "Pay the domain renewal" },
      ],
    },
    {
      id: "inbox",
      schedule: "Inbox and calendar",
      ranAt: "15:30",
      fresh: [
        {
          id: "call",
          text: "Lucas moved the roadmap call to 16:30 and asks you to confirm",
          note: "It overlaps the interview with Clara",
        },
      ],
      pending: [
        {
          id: "threads",
          text: "Two support threads from Northwind have no answer since Friday",
        },
      ],
      done: [{ id: "contract", text: "Archive the old hosting contract" }],
    },
  ],
  runs: [
    { at: "15:30", schedule: "Inbox and calendar", result: "1 new item" },
    { at: "15:00", schedule: "Inbox and calendar", result: "No change" },
    { at: "14:30", schedule: "Inbox and calendar", result: "No change" },
    { at: "11:00", schedule: "Inbox and calendar", result: "1 item done" },
    { at: "08:30", schedule: "Morning brief", result: "First card of the day" },
  ],
};

const PT: DayCardData = {
  title: "Segunda-feira, 4 de janeiro",
  groups: [
    {
      id: "brief",
      schedule: "Resumo da manhã",
      ranAt: "08:30",
      fresh: [],
      pending: [
        {
          id: "order",
          text: "Ana ainda não aprovou o pedido de compra 1182 das ferramentas de design",
          note: "O desconto termina hoje às 18:00",
        },
        { id: "copy", text: "Revisar o texto do checkout que Bruno enviou na quinta-feira" },
      ],
      done: [
        { id: "invoice", text: "Enviar a fatura de dezembro para a Northwind" },
        { id: "room", text: "Confirmar a sala de quarta-feira" },
        { id: "domain", text: "Pagar a renovação do domínio" },
      ],
    },
    {
      id: "inbox",
      schedule: "E-mail e agenda",
      ranAt: "15:30",
      fresh: [
        {
          id: "call",
          text: "Lucas mudou a reunião de planejamento para 16:30 e pede sua confirmação",
          note: "O horário coincide com a entrevista de Clara",
        },
      ],
      pending: [
        {
          id: "threads",
          text: "Duas conversas de suporte da Northwind estão sem resposta desde sexta-feira",
        },
      ],
      done: [{ id: "contract", text: "Arquivar o contrato antigo de hospedagem" }],
    },
  ],
  runs: [
    { at: "15:30", schedule: "E-mail e agenda", result: "1 item novo" },
    { at: "15:00", schedule: "E-mail e agenda", result: "Sem mudança" },
    { at: "14:30", schedule: "E-mail e agenda", result: "Sem mudança" },
    { at: "11:00", schedule: "E-mail e agenda", result: "1 item concluído" },
    { at: "08:30", schedule: "Resumo da manhã", result: "Primeiro cartão do dia" },
  ],
};

export const DAY: Record<DraftLocale, DayCardData> = { en: EN, "pt-BR": PT };

/** The same day after the limit: more new items than notices. */
const MORE: Record<DraftLocale, readonly DayItem[]> = {
  en: [
    { id: "label", text: "The courier returned the label for order 20417" },
    { id: "form", text: "Clara sent the signed form for the interview" },
  ],
  "pt-BR": [
    { id: "label", text: "A transportadora devolveu a etiqueta do pedido 20417" },
    { id: "form", text: "Clara enviou o formulário assinado da entrevista" },
  ],
};

export function busyDay(locale: DraftLocale): DayCardData {
  const day = DAY[locale];
  return {
    ...day,
    groups: day.groups.map(group =>
      group.id === "inbox" ? { ...group, fresh: [...group.fresh, ...MORE[locale]] } : group
    ),
  };
}

/** The same day when a read failed: nothing leaves the card and nothing new is claimed. */
export function incompleteDay(locale: DraftLocale): DayCardData {
  const day = DAY[locale];
  const result = locale === "en" ? "Incomplete, card kept" : "Incompleta, cartão mantido";
  return {
    ...day,
    groups: day.groups.map(group =>
      group.id === "inbox"
        ? { ...group, pending: [...group.fresh, ...group.pending], fresh: [] }
        : group
    ),
    runs: [{ ...day.runs[0]!, result, incomplete: true }, ...day.runs.slice(1)],
  };
}
