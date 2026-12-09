/**
 * Light-page SVG product captures for the billing series:
 * - `renderInvoicesTableSvg`: Invoices table with empty/legacy -> populated -> dual-read -> verified progression
 * - `renderPaymentHistorySvg`: Payment history list + detail drawer with UTC alignment & ledger reference diffs
 */
import { escSvg, wrapLightPageSvg } from "./svg-chrome";

interface InvoiceRow {
  readonly id: string;
  readonly customer: string;
  readonly status: "Paid" | "Pending" | "Draft";
  readonly ledger: string;
  readonly amount: string;
}

const INVOICE_ROWS: readonly InvoiceRow[] = [
  {
    id: "INV-1048",
    customer: "Northstar Logistics",
    status: "Paid",
    ledger: "ldg_92a1",
    amount: "$6,400.00",
  },
  {
    id: "INV-1047",
    customer: "Helios Health Systems",
    status: "Paid",
    ledger: "ldg_91f4",
    amount: "$4,820.00",
  },
  {
    id: "INV-1046",
    customer: "Redwood Freight Co.",
    status: "Pending",
    ledger: "ldg_91c0",
    amount: "$3,150.00",
  },
  {
    id: "INV-1045",
    customer: "Kestrel Labs Inc.",
    status: "Paid",
    ledger: "ldg_90e8",
    amount: "$5,290.00",
  },
  {
    id: "INV-1044",
    customer: "Veridian Retail",
    status: "Paid",
    ledger: "ldg_89b2",
    amount: "$2,780.00",
  },
  {
    id: "INV-1043",
    customer: "Solstice Energy",
    status: "Paid",
    ledger: "ldg_88d7",
    amount: "$2,240.00",
  },
];

function statusStyle(status: "Paid" | "Pending" | "Draft"): { bg: string; ink: string } {
  if (status === "Paid") return { bg: "#ecfdf5", ink: "#047857" };
  if (status === "Pending") return { bg: "#fffbeb", ink: "#b45309" };
  return { bg: "#f1f5f9", ink: "#475569" };
}

export function renderInvoicesTableSvg(step: number, width = 1440, height = 900): string {
  const compact = width <= 1040;
  const sidebarW = compact ? 0 : 210;
  const x = sidebarW + 32;
  const w = width - sidebarW - 64;
  const isEmpty = step === 0;
  const hasLedgerCol = step >= 2;
  const isFinalVerified = step >= 3;
  const pageNum = step >= 4 ? (step % 4) + 1 : 1;

  const totalText = isEmpty ? "$0.00" : isFinalVerified ? "$24,680.00" : "$18,420.00";
  const syncedText = isEmpty ? "0 / 0" : isFinalVerified ? "6 / 6 matched" : "4 / 6 matched";
  const pendingText = isEmpty ? "0" : isFinalVerified ? "0" : "2";

  const cardsY = 152;
  const cardGap = 16;
  const cardW = Math.floor((w - cardGap * 2) / 3);
  const kpiCards = [
    { label: "Total billed (Dec)", value: totalText, accent: "#0f172a" },
    { label: "Ledger parity", value: syncedText, accent: isFinalVerified ? "#047857" : "#b45309" },
    {
      label: "Pending reconciliation",
      value: pendingText,
      accent: isFinalVerified ? "#047857" : "#b45309",
    },
  ]
    .map((card, i) => {
      const cx = x + i * (cardW + cardGap);
      return [
        `<rect x="${cx}" y="${cardsY}" width="${cardW}" height="78" rx="8" fill="#f8fafc" stroke="#e2e8f0" stroke-width="1" />`,
        `<text x="${cx + 18}" y="${cardsY + 28}" fill="#64748b" font-family="system-ui,sans-serif" font-size="13" font-weight="500">${escSvg(card.label)}</text>`,
        `<text x="${cx + 18}" y="${cardsY + 58}" fill="${card.accent}" font-family="system-ui,sans-serif" font-size="24" font-weight="700">${escSvg(card.value)}</text>`,
      ].join("");
    })
    .join("");

  const bannerY = cardsY + 94;
  const banner = isFinalVerified
    ? [
        `<rect x="${x}" y="${bannerY}" width="${w}" height="42" rx="8" fill="#ecfdf5" stroke="#a7f3d0" stroke-width="1" />`,
        `<circle cx="${x + 20}" cy="${bannerY + 21}" r="6" fill="#10b981" />`,
        `<text x="${x + 36}" y="${bannerY + 26}" fill="#065f46" font-family="system-ui,sans-serif" font-size="14" font-weight="600">Ledger V2 dual-read verified: zero currency drift across 1,420 invoices</text>`,
      ].join("")
    : "";

  const tableY = isFinalVerified ? bannerY + 58 : cardsY + 98;
  const tableH = Math.max(240, height - tableY - 40);

  let tableBody: string;
  if (isEmpty) {
    const midX = x + w / 2;
    const midY = tableY + tableH / 2;
    tableBody = [
      `<rect x="${x}" y="${tableY}" width="${w}" height="${tableH}" rx="10" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
      `<rect x="${x}" y="${tableY}" width="${w}" height="44" rx="10" fill="#f8fafc" />`,
      `<line x1="${x}" y1="${tableY + 44}" x2="${x + w}" y2="${tableY + 44}" stroke="#e2e8f0" stroke-width="1" />`,
      `<text x="${x + 20}" y="${tableY + 27}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">INVOICE</text>`,
      `<text x="${x + 170}" y="${tableY + 27}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">CUSTOMER</text>`,
      `<text x="${x + w - 24}" y="${tableY + 27}" text-anchor="end" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">AMOUNT</text>`,
      `<rect x="${midX - 28}" y="${midY - 42}" width="56" height="40" rx="8" fill="#f1f5f9" stroke="#cbd5e1" stroke-width="1" />`,
      `<line x1="${midX - 14}" y1="${midY - 26}" x2="${midX + 14}" y2="${midY - 26}" stroke="#94a3b8" stroke-width="2" />`,
      `<line x1="${midX - 14}" y1="${midY - 16}" x2="${midX + 6}" y2="${midY - 16}" stroke="#cbd5e1" stroke-width="2" />`,
      `<text x="${midX}" y="${midY + 24}" text-anchor="middle" fill="#0f172a" font-family="system-ui,sans-serif" font-size="17" font-weight="600">No invoices migrated to Ledger V2 yet</text>`,
      `<text x="${midX}" y="${midY + 48}" text-anchor="middle" fill="#64748b" font-family="system-ui,sans-serif" font-size="14">Run the dual-read backfill to populate invoice rows and status pills.</text>`,
    ].join("");
  } else {
    const colInvoice = x + 20;
    const colCustomer = x + 150;
    const colStatus = x + Math.round(w * 0.48);
    const colLedger = x + Math.round(w * 0.66);
    const colAmount = x + w - 24;
    const rowH = compact ? 54 : 62;
    const visibleCount = Math.min(INVOICE_ROWS.length, Math.floor((tableH - 88) / rowH));

    const rowsSvg = INVOICE_ROWS.slice(0, visibleCount)
      .map((row, idx) => {
        const ry = tableY + 44 + idx * rowH;
        const effectiveStatus: "Paid" | "Pending" | "Draft" = isFinalVerified
          ? "Paid"
          : idx === 1 && step === 1
            ? "Draft"
            : row.status;
        const highlight = (step === 2 && idx === 2) || (isFinalVerified && idx === 2);
        const st = statusStyle(effectiveStatus);
        const amountStr = step === 1 ? row.amount.replace(".00", "") : row.amount;
        return [
          highlight
            ? `<rect x="${x + 1}" y="${ry}" width="${w - 2}" height="${rowH}" fill="${isFinalVerified ? "#f0fdf4" : "#fffbeb"}" />`
            : "",
          `<line x1="${x}" y1="${ry + rowH}" x2="${x + w}" y2="${ry + rowH}" stroke="#f1f5f9" stroke-width="1" />`,
          `<text x="${colInvoice}" y="${ry + rowH / 2 + 5}" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="13" font-weight="600">${row.id}</text>`,
          `<text x="${colCustomer}" y="${ry + rowH / 2 + 5}" fill="#1e293b" font-family="system-ui,sans-serif" font-size="14" font-weight="500">${escSvg(row.customer)}</text>`,
          `<rect x="${colStatus}" y="${ry + rowH / 2 - 12}" width="76" height="24" rx="12" fill="${st.bg}" />`,
          `<text x="${colStatus + 38}" y="${ry + rowH / 2 + 4}" text-anchor="middle" fill="${st.ink}" font-family="system-ui,sans-serif" font-size="12" font-weight="600">${effectiveStatus}</text>`,
          hasLedgerCol
            ? `<text x="${colLedger}" y="${ry + rowH / 2 + 5}" fill="#475569" font-family="ui-monospace,SFMono-Regular,monospace" font-size="13">${row.ledger}</text>`
            : "",
          `<text x="${colAmount}" y="${ry + rowH / 2 + 5}" text-anchor="end" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14" font-weight="600">${amountStr}</text>`,
        ].join("");
      })
      .join("");

    tableBody = [
      `<rect x="${x}" y="${tableY}" width="${w}" height="${tableH}" rx="10" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
      `<rect x="${x}" y="${tableY}" width="${w}" height="44" rx="10" fill="#f8fafc" />`,
      `<line x1="${x}" y1="${tableY + 44}" x2="${x + w}" y2="${tableY + 44}" stroke="#e2e8f0" stroke-width="1" />`,
      `<text x="${colInvoice}" y="${tableY + 27}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">INVOICE</text>`,
      `<text x="${colCustomer}" y="${tableY + 27}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">CUSTOMER</text>`,
      `<text x="${colStatus}" y="${tableY + 27}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">STATUS</text>`,
      hasLedgerCol
        ? `<text x="${colLedger}" y="${tableY + 27}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">LEDGER REF</text>`
        : "",
      `<text x="${colAmount}" y="${tableY + 27}" text-anchor="end" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">AMOUNT</text>`,
      rowsSvg,
      `<text x="${x + 20}" y="${tableY + tableH - 14}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12">Showing page ${pageNum} of 9 · ${compact ? "Compact viewport (960 × 720)" : "Desktop viewport (1440 × 900)"}</text>`,
    ].join("");
  }

  return wrapLightPageSvg({
    width,
    height,
    url: `app.acme-billing.test/invoices${pageNum > 1 ? `?page=${pageNum}` : ""}`,
    activeNav: "Invoices",
    title: "Invoices",
    subtitle: isEmpty
      ? "Legacy ledger view prior to V2 backfill"
      : isFinalVerified
        ? "Production ledger V2 table with currency formatting and parity check"
        : "Dual-read billing table with live status and reconciliation columns",
    badge: isEmpty
      ? { text: "Legacy V1", tone: "neutral" }
      : isFinalVerified
        ? { text: "Ledger V2 · Verified", tone: "success" }
        : { text: "Dual-read", tone: "warn" },
    primaryAction: isFinalVerified ? "Export CSV" : undefined,
    body: `${kpiCards}${banner}${tableBody}`,
  }).uri;
}

export function renderPaymentHistorySvg(step: number, width = 1440, height = 900): string {
  const sidebarW = 210;
  const x = sidebarW + 32;
  const w = width - sidebarW - 64;
  const topY = 152;
  const bodyH = height - topY - 40;
  const drawerOpen = step >= 1;
  const utcAligned = step >= 2;
  const hasLedgerRef = step >= 3;

  const listW = drawerOpen ? Math.round(w * 0.56) : w;
  const drawerX = x + listW + 20;
  const drawerW = w - listW - 20;

  const payments = [
    {
      id: "PAY-8821",
      customer: "Northstar Logistics",
      time: utcAligned ? "14:22 UTC" : "2:22 PM",
      amt: "$4,200.00",
      refund: false,
    },
    {
      id: "PAY-8820",
      customer: "Helios Health Systems",
      time: utcAligned ? "14:18 UTC" : "2:18 PM",
      amt: "$1,850.00",
      refund: false,
    },
    {
      id: "PAY-8819",
      customer: "Redwood Freight Co.",
      time: utcAligned ? "14:14 UTC" : "2:14 PM",
      amt: "-$320.00",
      refund: true,
    },
    {
      id: "PAY-8818",
      customer: "Kestrel Labs Inc.",
      time: utcAligned ? "13:52 UTC" : "1:52 PM",
      amt: "$940.00",
      refund: false,
    },
    {
      id: "PAY-8817",
      customer: "Veridian Retail",
      time: utcAligned ? "13:31 UTC" : "1:31 PM",
      amt: "$2,110.00",
      refund: false,
    },
  ];

  const listRows = payments
    .map((p, idx) => {
      const ry = topY + 52 + idx * 78;
      const selected = drawerOpen && idx === 2;
      return [
        `<rect x="${x + 1}" y="${ry}" width="${listW - 2}" height="78" fill="${selected ? "#eff6ff" : "#ffffff"}" />`,
        selected ? `<rect x="${x + 1}" y="${ry}" width="4" height="78" fill="#2563eb" />` : "",
        `<line x1="${x}" y1="${ry + 78}" x2="${x + listW}" y2="${ry + 78}" stroke="#f1f5f9" stroke-width="1" />`,
        `<text x="${x + 20}" y="${ry + 32}" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14" font-weight="700">${p.id}</text>`,
        p.refund
          ? `<rect x="${x + 108}" y="${ry + 16}" width="64" height="22" rx="11" fill="#fef2f2" /><text x="${x + 140}" y="${ry + 31}" text-anchor="middle" fill="#b91c1c" font-family="system-ui,sans-serif" font-size="11" font-weight="600">Refund</text>`
          : "",
        `<text x="${x + 20}" y="${ry + 56}" fill="#64748b" font-family="system-ui,sans-serif" font-size="13">${escSvg(p.customer)} · ${p.time}</text>`,
        `<text x="${x + listW - 20}" y="${ry + 44}" text-anchor="end" fill="${p.refund ? "#b91c1c" : "#0f172a"}" font-family="ui-monospace,SFMono-Regular,monospace" font-size="15" font-weight="600">${p.amt}</text>`,
      ].join("");
    })
    .join("");

  const listCard = [
    `<rect x="${x}" y="${topY}" width="${listW}" height="${bodyH}" rx="10" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
    `<rect x="${x}" y="${topY}" width="${listW}" height="52" rx="10" fill="#f8fafc" />`,
    `<line x1="${x}" y1="${topY + 52}" x2="${x + listW}" y2="${topY + 52}" stroke="#e2e8f0" stroke-width="1" />`,
    `<text x="${x + 20}" y="${topY + 32}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="14" font-weight="600">Recent settlements (5)</text>`,
    listRows,
  ].join("");

  const drawer = drawerOpen
    ? [
        `<rect x="${drawerX}" y="${topY}" width="${drawerW}" height="${bodyH}" rx="10" fill="#f8fafc" stroke="#cbd5e1" stroke-width="1" />`,
        `<text x="${drawerX + 24}" y="${topY + 36}" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="17" font-weight="700">PAY-8819</text>`,
        `<text x="${drawerX + 24}" y="${topY + 60}" fill="#64748b" font-family="system-ui,sans-serif" font-size="13">Redwood Freight Co. · Partial refund</text>`,
        `<line x1="${drawerX + 24}" y1="${topY + 78}" x2="${drawerX + drawerW - 24}" y2="${topY + 78}" stroke="#e2e8f0" stroke-width="1" />`,
        // Settlement timestamp field
        `<text x="${drawerX + 24}" y="${topY + 110}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">SETTLED AT</text>`,
        `<text x="${drawerX + 24}" y="${topY + 134}" fill="${utcAligned ? "#047857" : "#0f172a"}" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14" font-weight="600">${utcAligned ? "2026-12-09 14:14:02 UTC" : "Dec 9, 2:14 PM (local)"}</text>`,
        // Line items (indented when utcAligned)
        `<text x="${drawerX + 24}" y="${topY + 182}" fill="#64748b" font-family="system-ui,sans-serif" font-size="12" font-weight="600">LINE ITEMS</text>`,
        `<rect x="${drawerX + 24}" y="${topY + 196}" width="${drawerW - 48}" height="128" rx="8" fill="#ffffff" stroke="#e2e8f0" stroke-width="1" />`,
        `<text x="${drawerX + 40}" y="${topY + 228}" fill="#1e293b" font-family="system-ui,sans-serif" font-size="14">Original charge (INV-1046)</text>`,
        `<text x="${drawerX + drawerW - 40}" y="${topY + 228}" text-anchor="end" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14">$1,850.00</text>`,
        `<text x="${drawerX + (utcAligned ? 58 : 40)}" y="${topY + 264}" fill="#b91c1c" font-family="system-ui,sans-serif" font-size="14">${utcAligned ? "↳ Refund line adjustment" : "Refund line adjustment"}</text>`,
        `<text x="${drawerX + drawerW - 40}" y="${topY + 264}" text-anchor="end" fill="#b91c1c" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14">-$320.00</text>`,
        `<line x1="${drawerX + 40}" y1="${topY + 282}" x2="${drawerX + drawerW - 40}" y2="${topY + 282}" stroke="#e2e8f0" stroke-width="1" />`,
        `<text x="${drawerX + 40}" y="${topY + 308}" fill="#0f172a" font-family="system-ui,sans-serif" font-size="14" font-weight="700">Net settled</text>`,
        `<text x="${drawerX + drawerW - 40}" y="${topY + 308}" text-anchor="end" fill="#0f172a" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14" font-weight="700">$1,530.00</text>`,
        // Ledger footer
        hasLedgerRef
          ? [
              `<rect x="${drawerX + 24}" y="${topY + 356}" width="${drawerW - 48}" height="54" rx="8" fill="#ecfdf5" stroke="#a7f3d0" stroke-width="1" />`,
              `<text x="${drawerX + 40}" y="${topY + 380}" fill="#065f46" font-family="system-ui,sans-serif" font-size="12" font-weight="600">LEDGER REFERENCE</text>`,
              `<text x="${drawerX + 40}" y="${topY + 400}" fill="#047857" font-family="ui-monospace,SFMono-Regular,monospace" font-size="14" font-weight="700">ldg_01JFX92K · Verified</text>`,
            ].join("")
          : "",
      ].join("")
    : "";

  return wrapLightPageSvg({
    width,
    height,
    url: "app.acme-billing.test/payments/history",
    activeNav: "Payments",
    title: "Payment history",
    subtitle: drawerOpen
      ? "Settlement feed with payment detail drawer and refund breakdown"
      : "Baseline settlement list before opening payment detail drawer",
    badge: hasLedgerRef
      ? { text: "UTC + Ledger ref", tone: "success" }
      : utcAligned
        ? { text: "UTC aligned", tone: "info" }
        : { text: "Baseline", tone: "neutral" },
    body: `${listCard}${drawer}`,
  }).uri;
}
