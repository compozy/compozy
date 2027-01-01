/** Runs and discarded events of the example automations, in both languages. */
import type { StateGlyphState } from "@compozy/ui";

import type { DraftLocale } from "../always-on-parity-shared/locale";
import type { FilterRow } from "./filter-rules";

export interface HistoryRow {
  id: string;
  /** A quiet row stands for many checks without a change. */
  quiet?: string;
  glyph: StateGlyphState;
  status: string;
  result: string;
  took: string;
  at: string;
  detail?: string;
}

export const JOB_RUNS: Record<DraftLocale, readonly HistoryRow[]> = {
  en: [
    {
      id: "quiet-today",
      quiet: "Checked 4 times since 14:10",
      glyph: "idle",
      status: "No change",
      result: "",
      took: "",
      at: "15:40",
    },
    {
      id: "replies",
      glyph: "done",
      status: "Completed",
      result: "Draft the replies to late customers",
      took: "1m 12s",
      at: "13:40",
      detail: "2 orders changed. The action ran one time and wrote 2 drafts in Gmail.",
    },
    {
      id: "quiet-long",
      quiet: "Checked 47 times since yesterday 14:10",
      glyph: "idle",
      status: "No change",
      result: "",
      took: "",
      at: "13:10",
    },
    {
      id: "limit",
      glyph: "attention",
      status: "Action not run",
      result: "The limit of 5 actions for the day was reached",
      took: "41s",
      at: "Yesterday 13:40",
      detail: "1 order changed. Assistant reported it in its conversation and ran nothing.",
    },
    {
      id: "check-failed",
      glyph: "attention",
      status: "Check failed",
      result: "The address did not answer. The agent did not start.",
      took: "30s",
      at: "January 2, 22:10",
      detail: "The next check at 22:40 answered. After three failures you get one notice.",
    },
    {
      id: "gone",
      glyph: "attention",
      status: "Action not found",
      result: "send-late-notice is not in HEARTBEAT.md",
      took: "38s",
      at: "January 2, 09:10",
      detail: "The action was renamed or removed. Choose another one in Then run.",
    },
  ],
  "pt-BR": [
    {
      id: "quiet-today",
      quiet: "Verificado 4 vezes desde 14:10",
      glyph: "idle",
      status: "Sem mudança",
      result: "",
      took: "",
      at: "15:40",
    },
    {
      id: "replies",
      glyph: "done",
      status: "Concluída",
      result: "Escrever respostas para clientes com atraso",
      took: "1m 12s",
      at: "13:40",
      detail: "2 pedidos mudaram. A ação rodou uma vez e criou 2 rascunhos no Gmail.",
    },
    {
      id: "quiet-long",
      quiet: "Verificado 47 vezes desde ontem 14:10",
      glyph: "idle",
      status: "Sem mudança",
      result: "",
      took: "",
      at: "13:10",
    },
    {
      id: "limit",
      glyph: "attention",
      status: "Ação não executada",
      result: "O limite de 5 ações do dia foi atingido",
      took: "41s",
      at: "Ontem 13:40",
      detail: "1 pedido mudou. O Assistant avisou na conversa e não executou nada.",
    },
    {
      id: "check-failed",
      glyph: "attention",
      status: "Verificação falhou",
      result: "O endereço não respondeu. O agente não iniciou.",
      took: "30s",
      at: "2 de janeiro, 22:10",
      detail:
        "A próxima verificação, às 22:40, respondeu. Depois de três falhas você recebe um aviso.",
    },
    {
      id: "gone",
      glyph: "attention",
      status: "Ação não encontrada",
      result: "send-late-notice não está no HEARTBEAT.md",
      took: "38s",
      at: "2 de janeiro, 09:10",
      detail: "A ação foi renomeada ou removida. Escolha outra em Depois, executar.",
    },
  ],
};

export const TRIGGER_RUNS: Record<DraftLocale, readonly HistoryRow[]> = {
  en: [
    {
      id: "issue-1284",
      glyph: "done",
      status: "Completed",
      result: "#1284 The coupon field stays red after I remove the coupon",
      took: "3m 04s",
      at: "15:05",
      detail: "Issue Triage found the code and wrote the first answer as a draft.",
    },
    {
      id: "issue-1279",
      glyph: "done",
      status: "Completed",
      result: "#1279 Checkout shows two totals in Safari",
      took: "2m 51s",
      at: "Yesterday 18:20",
      detail: "Issue Triage found the code and wrote the first answer as a draft.",
    },
  ],
  "pt-BR": [
    {
      id: "issue-1284",
      glyph: "done",
      status: "Concluída",
      result: "#1284 The coupon field stays red after I remove the coupon",
      took: "3m 04s",
      at: "15:05",
      detail: "O Issue Triage encontrou o código e escreveu a primeira resposta em rascunho.",
    },
    {
      id: "issue-1279",
      glyph: "done",
      status: "Concluída",
      result: "#1279 Checkout shows two totals in Safari",
      took: "2m 51s",
      at: "Ontem 18:20",
      detail: "O Issue Triage encontrou o código e escreveu a primeira resposta em rascunho.",
    },
  ],
};

export interface DiscardedEvent {
  id: string;
  title: string;
  failed: Omit<FilterRow, "id">;
  /** The event does not have the field at all. */
  absent?: boolean;
  /** Minutes before the clock of the draft, 15:40. */
  at: Record<DraftLocale, string>;
}

const LABEL = { field: "labels", op: "contains", value: "bug" } as const;
const BOT = { field: "author", op: "not_equals", value: "dependabot[bot]" } as const;
const same = (at: string) => ({ en: at, "pt-BR": at });

export const DISCARDED: readonly DiscardedEvent[] = [
  {
    id: "1286",
    title: "#1286 Can I pay one order with two cards?",
    failed: LABEL,
    at: same("15:25"),
  },
  {
    id: "1285",
    title: "#1285 Bump the image library from 4.1.0 to 4.1.3",
    failed: BOT,
    at: same("15:10"),
  },
  {
    id: "1283",
    title:
      "#1283 The size guide is not in Portuguese, and the numbers are in inches for all countries",
    failed: LABEL,
    absent: true,
    at: same("14:35"),
  },
  {
    id: "1282",
    title: "#1282 Show the delivery date before the checkout",
    failed: LABEL,
    at: same("11:50"),
  },
  {
    id: "1281",
    title: "#1281 Bump the test runner from 5.0.2 to 5.1.0",
    failed: BOT,
    at: { en: "Yesterday 21:15", "pt-BR": "Ontem 21:15" },
  },
];
