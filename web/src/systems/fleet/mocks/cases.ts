/** Hand-written snapshots for the special cases: one computer, problems, lost parents, long text. */
import type { FleetComputer, FleetSession, FleetSnapshot } from "../contract";
import {
  DEVBOX,
  GPU_VM,
  HETZNER,
  MACBOOK,
  MINI_BUILD,
  OLD_LAPTOP,
  STUDIO,
  WORKSTATION,
  message,
  ready,
  session,
  withLink,
} from "./build";
import { MACBOOK_DAY } from "./day";

export function oneComputerScenario(): FleetSnapshot {
  return ready(
    [MACBOOK],
    [
      ...MACBOOK_DAY,
      session({
        id: "answer-issue",
        on: MACBOOK,
        title: "Answer issue 2417",
        activity: "Reproduces the bug",
        age: 19,
      }),
      session({
        id: "watch-inbox",
        on: MACBOOK,
        title: "Release watch",
        activity: "Found no new release",
        state: "idle",
        alwaysOn: { nextCheck: "15:00" },
        project: "platform-infra",
        age: 3_100,
      }),
    ],
    [message("fix-form", "ship-checkout", "message", 14)]
  );
}

export function computerProblemsScenario(): FleetSnapshot {
  const studio = withLink(STUDIO, "reconnecting", "20 seconds ago");
  return ready(
    [
      MACBOOK,
      studio,
      WORKSTATION,
      withLink(GPU_VM, "incompatible", "yesterday"),
      withLink(MINI_BUILD, "needs_pro", "3 days ago"),
      withLink(OLD_LAPTOP, "failed", "12 days ago"),
      withLink(HETZNER, "connecting", "5 minutes ago"),
    ],
    [
      ...MACBOOK_DAY,
      session({
        id: "fix-refunds",
        on: studio,
        title: "Fix refunds",
        activity: "Compared the ledger with the bank file",
        state: "asleep",
        project: "payments-platform",
        age: 133,
      }),
      session({
        id: "move-payments",
        on: studio,
        parent: "fix-refunds",
        title: "Move payments",
        activity: "Copied rows to payouts_v2, 62%",
        state: "asleep",
        project: "payments-platform",
        age: 120,
      }),
      session({
        id: "docs-site",
        on: WORKSTATION,
        title: "Docs site",
        activity: "Rebuilt the receipts pages",
        state: "asleep",
        provider: "gemini",
        project: "docs-site",
        age: 260,
      }),
      session({
        id: "broken-links",
        on: WORKSTATION,
        parent: "docs-site",
        title: "Broken links",
        activity: "Found 7 broken links",
        state: "asleep",
        provider: "codex",
        project: "docs-site",
        age: 242,
      }),
      // Its computer does not answer, so nobody knows when it checks again.
      session({
        id: "backup-watch",
        on: WORKSTATION,
        title: "Backup watch",
        activity: "The last copy was good",
        state: "asleep",
        project: "platform-infra",
        alwaysOn: {},
        age: 4_320,
      }),
    ]
  );
}

export function lostParentScenario(): FleetSnapshot {
  return ready(
    [MACBOOK, STUDIO, DEVBOX, WORKSTATION],
    [
      session({
        id: "ship-checkout",
        on: MACBOOK,
        title: "Ship checkout",
        activity: "Merges the form and the cart",
        age: 96,
      }),
      session({
        id: "write-tests",
        on: MACBOOK,
        parent: "ship-checkout",
        title: "Write tests",
        activity: "Runs checkout.spec.ts, 41 of 58",
        provider: "gemini",
        age: 84,
      }),
      session({
        id: "record-demo",
        on: STUDIO,
        parent: "ship-checkout",
        title: "Record the demo",
        activity: "Captures the mobile flow",
        provider: "codex",
        age: 47,
      }),
      session({
        id: "cut-video",
        on: STUDIO,
        parent: "record-demo",
        title: "Cut the video",
        activity: "Trims the pauses",
        age: 31,
      }),
      session({
        id: "add-captions",
        on: STUDIO,
        parent: "record-demo",
        title: "Add captions",
        activity: "Writes the Spanish text",
        provider: "gemini",
        age: 24,
      }),
      session({
        id: "check-pages",
        on: STUDIO,
        parent: "docs-site",
        title: "Check the pages",
        activity: "Compares 48 pages",
        project: "docs-site",
        age: 140,
      }),
      session({
        id: "clean-archive",
        on: DEVBOX,
        parent: "removed-session",
        title: "Clean the archive",
        activity: "Sorts the 2024 files",
        project: "platform-infra",
        age: 205,
      }),
      session({
        id: "zip-exports",
        on: DEVBOX,
        parent: "clean-archive",
        title: "Zip the exports",
        activity: "Packs 312 files",
        provider: "codex",
        project: "platform-infra",
        age: 170,
      }),
      session({
        id: "delete-temp",
        on: DEVBOX,
        parent: "clean-archive",
        title: "Delete temp files",
        activity: "Asks to delete files",
        state: "needs_you",
        question: "Can I delete the old exports folder?",
        project: "platform-infra",
        age: 151,
      }),
      session({
        id: "check-quota",
        on: DEVBOX,
        parent: "another-removed-session",
        title: "Check the quota",
        activity: "Reads the disk report",
        provider: "opencode",
        project: "platform-infra",
        age: 88,
      }),
      session({
        id: "docs-site",
        on: WORKSTATION,
        title: "Docs site",
        activity: "Rebuilt the receipts pages",
        state: "asleep",
        provider: "gemini",
        project: "docs-site",
        age: 260,
      }),
      session({
        id: "broken-links",
        on: WORKSTATION,
        parent: "docs-site",
        title: "Broken links",
        activity: "Found 7 broken links",
        state: "asleep",
        provider: "codex",
        project: "docs-site",
        age: 242,
      }),
    ]
  );
}

const LONG_COMPUTERS: readonly FleetComputer[] = [
  { ...MACBOOK, name: "MacBook Pro de Conceição Magalhães (16 polegadas, escritório)" },
  { ...STUDIO, name: "東京オフィスの共有スタジオ機" },
  { ...DEVBOX, name: "build-runner-linux-arm64-eu-central-1b-production-07" },
];

type LongRow = readonly [title: string, activity: string, provider: string];

const LONG_FAMILIES: readonly (readonly LongRow[])[] = [
  [
    [
      "Migração completa do formulário de cobrança com validação de endereço e parcelamento",
      "Compara as regras de validação antigas com as novas antes de remover o código anterior",
      "claude",
    ],
    [
      "Revisão ortográfica e gramatical das páginas de configuração",
      "Corrige acentuação em 'pagamentos à vista' e 'transações não concluídas'",
      "gemini",
    ],
    ["Ação", "Lê", "codex"],
    [
      "Investigate_why_the_reconciliation_job_double_counts_partial_refunds_since_v2.14.0",
      "packages/payments/src/reconciliation/partial-refund-aggregator.integration.spec.ts",
      "claude",
    ],
  ],
  [
    ["決済フォームの不具合を修正する", "テストを実行しています（58件中41件）", "codex"],
    ["환불 처리 속도 개선", "느린 쿼리를 분석하는 중입니다", "claude"],
    ["为结账页面添加分期付款选项并更新所有相关文档", "正在检查银行规则", "gemini"],
    ["🚀🚀 Ship it 🎉 👩‍💻", "Waits for ✅ from CI 🧪", "claude"],
  ],
  [
    [
      "Überprüfung der Rückerstattungsgeschwindigkeitsbegrenzung",
      "Liest die Datenschutzgrundverordnungsunterlagen",
      "claude",
    ],
    ["مراجعة صفحة الدفع", "يقرأ ملف الإعدادات", "opencode"],
  ],
];
const LONG_QUESTION =
  "Posso remover a coluna 'endereço_de_cobrança_antigo' da tabela de pagamentos em produção depois de copiar os 1.204.331 registros para a nova estrutura?";

export function longTextScenario(): FleetSnapshot {
  const sessions: FleetSession[] = LONG_FAMILIES.flatMap((rows, family) => {
    const leaderId = `long-${family}-0`;
    return rows.map(([title, activity, provider], index) =>
      session({
        id: `long-${family}-${index}`,
        on: LONG_COMPUTERS[family]!,
        parent: index === 0 ? undefined : leaderId,
        title,
        activity,
        provider,
        age: 120 - family * 9 - index * 13,
        ...(family === 0 && index === 1
          ? { state: "needs_you" as const, question: LONG_QUESTION }
          : {}),
      })
    );
  });
  return ready(LONG_COMPUTERS, sessions, [message("long-1-0", "long-0-0", "file", 18)]);
}
