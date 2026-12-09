/**
 * Extended specimen trees for `transcript-components-00-vocabulary`: every `chart` kind
 * (`line`, `area`, `bar` + limit, `stacked`, `sparkline`, `heatmap`, plus empty state),
 * `list` (rows + check + ranked bars), `timeline` (steps + agenda), typed `table`,
 * `image` + `gallery`, `draft`, `sources`, and `choice`.
 */
import widePreviewImg from "../landing/assets/s-session.jpg";
import marcusImg from "../transcript-components-shared/assets/person-marcus.jpg";
import priyaImg from "../transcript-components-shared/assets/person-priya.jpg";
import sofiaImg from "../transcript-components-shared/assets/person-sofia.jpg";
import cantinhoImg from "../transcript-components-shared/assets/restaurant-cantinho.jpg";
import pradoImg from "../transcript-components-shared/assets/restaurant-prado.jpg";
import tabernaImg from "../transcript-components-shared/assets/restaurant-taberna.jpg";
import benchmarksImg from "../transcript-components-shared/assets/social-benchmarks.jpg";
import demoReelImg from "../transcript-components-shared/assets/social-demo-reel.jpg";
import type { TranscriptBlock } from "../transcript-components-shared/types";

export const CHART_LINE_AND_AREA_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "chart-bar",
      title: "Chart — line (current vs previous) & area",
      subtitle: "AffectUI TrendChart · neutral viz ink · dashed previous period · direct end labels",
    },
    children: [
      {
        type: "chart",
        props: {
          kind: "line",
          labels: ["Wed", "Thu", "Fri", "Sat", "Sun", "Mon", "Tue"],
          series: [
            { label: "This week", values: [28, 31, 35, 29, 24, 32, 35] },
            { label: "Last week", values: [24, 26, 29, 25, 22, 28, 32], previous: true },
          ],
          format: "number",
          height: 140,
          caption: "kind: line · hover or use arrow keys to inspect exact points",
        },
      },
      {
        type: "chart",
        props: {
          kind: "area",
          labels: ["12:00", "15:00", "18:00", "21:00", "00:00", "03:00", "06:00", "09:00"],
          series: [{ label: "Lisbon temp", values: [21, 22, 18, 15, 13, 12, 12, 16] }],
          format: "temp:C",
          zero: false,
          height: 112,
          caption: "kind: area · zero: false zooms around narrow ranges",
        },
      },
    ],
  },
};

export const CHART_BAR_STACKED_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "aws",
      title: "Chart — bar with limit cap & stacked bars",
      subtitle: "AffectUI TokenBudget over-limit gradient + BreakdownChart toggleable legend chips",
    },
    children: [
      {
        type: "chart",
        props: {
          kind: "bar",
          labels: ["Nov 2", "Nov 9", "Nov 16", "Nov 23", "Nov 30", "Dec 7"],
          series: [{ label: "Weekly spend", values: [3820, 4110, 4290, 4460, 5180, 4890] }],
          format: "currency:USD",
          limit: { value: 4500, label: "Cap · $4.5k" },
          height: 136,
          caption: "kind: bar · bars crossing limit highlight only the over-cap portion in warning",
        },
      },
      {
        type: "chart",
        props: {
          kind: "stacked",
          labels: ["Jul", "Aug", "Sep"],
          series: [
            { label: "Payroll", values: [196000, 202000, 208000] },
            { label: "Infra", values: [54000, 58000, 62000] },
            { label: "Marketing", values: [42000, 45000, 49000] },
            { label: "Ops", values: [26000, 26000, 27000] },
          ],
          format: "currency:USD",
          height: 140,
          caption: "kind: stacked · ink alpha ramp + toggleable series chips",
        },
      },
    ],
  },
};

export const CHART_SPARKLINE_HEATMAP_EMPTY_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "activity",
      title: "Chart — sparkline, dot-grid heatmap & empty state",
      subtitle: "AffectUI TrendChart sparkline tag + ToolActivity heatmap (4-way keyboard nav)",
    },
    children: [
      {
        type: "chart",
        props: {
          kind: "sparkline",
          labels: ["Dec 3", "Dec 4", "Dec 5", "Dec 6", "Dec 7", "Dec 8", "Dec 9"],
          series: [{ label: "Open issues", values: [56, 54, 53, 52, 50, 49, 47] }],
          format: "number",
          height: 40,
          caption: "kind: sparkline · compact inline tag on hover",
        },
      },
      {
        type: "chart",
        props: {
          kind: "heatmap",
          labels: ["2", "3", "4", "5", "6", "7", "8", "9"],
          tooltipLabels: [
            "Dec 2", "Dec 3", "Dec 4", "Dec 5",
            "Dec 6", "Dec 7", "Dec 8", "Dec 9",
          ],
          unit: "calls",
          series: [
            { label: "sheets", values: [4, 7, 12, 9, 0, 2, 11, 14] },
            { label: "stripe", values: [2, 3, 5, 4, 1, 0, 6, 8] },
            { label: "github", values: [18, 22, 15, 24, 6, 4, 19, 21] },
          ],
          caption: "kind: heatmap · dot intensity scales per row peak",
        },
      },
      {
        type: "chart",
        props: {
          kind: "line",
          labels: ["Mon", "Tue", "Wed", "Thu", "Fri"],
          series: [{ label: "Refunds", values: [0, 0, 0, 0, 0] }],
          height: 84,
          emptyText: "No refunds recorded in this window",
        },
      },
    ],
  },
};

export const LIST_AND_CHECKLIST_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "layers",
      title: "List — ranked rows, thumbnails, avatars & interactive checklist",
      subtitle: "≥ 36 px rows · hairline dividers · ranked bar fill · N more disclosure",
    },
    children: [
      {
        type: "list",
        props: {
          max: 3,
          items: [
            {
              id: "l-1",
              title: "60-second workspace walkthrough",
              subtitle: "LinkedIn · Dec 3",
              lead: { kind: "image", url: demoReelImg, alt: "Desk laptop thumbnail" },
              trailing: { value: 22400, format: "compact", subtext: "5.1% eng" },
              barShare: 1,
            },
            {
              id: "l-2",
              title: "Kestrel Health · Annual Platform",
              subtitle: "Sofia Mendes · closes Dec 18",
              lead: { kind: "avatar", name: "Sofia Mendes", image: sofiaImg },
              trailing: {
                value: 68000,
                format: "currency:USD",
                badge: { label: "Contract", tone: "success" },
              },
              barShare: 0.72,
            },
            {
              id: "l-3",
              title: "Latency benchmarks across 4 ACP providers",
              subtitle: "X · Dec 5",
              lead: { kind: "image", url: benchmarksImg, alt: "Aluminum bars visual" },
              trailing: { value: 15200, format: "compact", subtext: "4.2% eng" },
              barShare: 0.54,
            },
            {
              id: "l-4",
              title: "Retry-After header ignored on 429 batch writes",
              subtitle: "acme/sdk-ts · #412",
              lead: { kind: "rank", rank: 4 },
              trailing: { text: "29d", badge: { label: "Overdue", tone: "warning" } },
            },
          ],
        },
      },
      {
        type: "list",
        props: {
          variant: "check",
          items: [
            { id: "ck-1", title: "Verify Q3 P&L margin totals with Finance", checked: true },
            { id: "ck-2", title: "Publish Annex XI summary template", checked: false },
            { id: "ck-3", title: "Confirm Chiado dinner reservation for 4", checked: false },
          ],
        },
      },
    ],
  },
};

export const TIMELINE_AND_TABLE_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "calendar",
      title: "Timeline (steps & agenda) & typed Table",
      subtitle: "AffectUI CommitTrail + DataTable with totals row and Copy as spreadsheet (TSV)",
    },
    children: [
      {
        type: "timeline",
        props: {
          variant: "steps",
          entries: [
            { id: "s1", time: "06:44", title: "Arrived at Lisbon depot", state: "done" },
            {
              id: "s2",
              time: "09:15",
              title: "Out for delivery",
              detail: "Courier van #14 · Chiado route",
              state: "current",
            },
            { id: "s3", time: "16:00–18:00", title: "Delivered", state: "upcoming" },
          ],
        },
      },
      {
        type: "timeline",
        props: {
          variant: "agenda",
          entries: [
            {
              id: "a1",
              time: "12:15",
              end: "13:00",
              title: "Q4 pipeline review",
              detail: "Google Meet",
              state: "current",
              tag: { label: "Sales", tone: "info" },
              avatars: [
                { name: "Marcus Okafor", image: marcusImg },
                { name: "Priya Nair", image: priyaImg },
              ],
            },
            {
              id: "a2",
              time: "15:00",
              end: "15:45",
              title: "1:1 with Priya Nair",
              detail: "Zoom · Q1 roadmap draft",
              state: "upcoming",
              tag: "Team",
              avatars: [{ name: "Priya Nair", image: priyaImg }],
            },
          ],
        },
      },
      {
        type: "table",
        props: {
          copyable: true,
          highlight: "sep",
          columns: [
            { key: "month", label: "Month" },
            { key: "owner", label: "Owner", kind: "person" },
            { key: "trend", label: "Trend", kind: "sparkline", align: "right" },
            { key: "net", label: "Net", kind: "number", format: "currency:USD", align: "right" },
            { key: "margin", label: "Margin", kind: "delta", format: "percent", align: "right" },
          ],
          rows: [
            {
              id: "aug",
              cells: {
                month: "August",
                owner: { name: "Sofia Mendes", image: sofiaImg },
                trend: { values: [88, 94, 102, 117] },
                net: 117000,
                margin: 26.1,
              },
            },
            {
              id: "sep",
              cells: {
                month: "September",
                owner: { name: "Marcus Okafor", image: marcusImg },
                trend: { values: [112, 126, 138, 149] },
                net: 149000,
                margin: 30.1,
              },
            },
          ],
          totals: {
            month: "Total",
            owner: "2 months",
            trend: "",
            net: 266000,
            margin: 28.2,
          },
        },
      },
    ],
  },
};

export const MEDIA_AND_GALLERY_SPECIMEN: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: {
      icon: "places",
      title: "Media — gallery grid & single image",
      subtitle: "Responsive 2–3 column grid (never a carousel) + bundled local assets",
    },
    children: [
      {
        type: "gallery",
        props: {
          columns: 3,
          items: [
            {
              id: "g1",
              image: tabernaImg,
              title: "Taberna da Rua das Flores",
              subtitle: "Seasonal petiscos",
              badge: { label: "4.8", tone: "success" },
              meta: ["€€", "3 min"],
            },
            {
              id: "g2",
              image: pradoImg,
              title: "Prado",
              subtitle: "Farm-to-table Portuguese",
              badge: { label: "4.7", tone: "success" },
              meta: ["€€€", "7 min"],
            },
            {
              id: "g3",
              image: cantinhoImg,
              title: "Cantinho do Avillez",
              subtitle: "Chiado bistro",
              badge: { label: "4.6", tone: "neutral" },
              meta: ["€€€", "2 min"],
            },
          ],
        },
      },
      {
        type: "image",
        props: {
          url: widePreviewImg,
          alt: "CompozyOS desktop session preview",
          aspect: "wide",
        },
      },
    ],
  },
};
