/**
 * Chart, breakdown, list, timeline, and gallery fixtures for `ComponentBlock` stories, shaped like
 * the transcript-components `_dx.md` node reference.
 */
import type { TranscriptBlock } from "../component-block/types";

const DAYS = [
  "Jun 1",
  "Jun 2",
  "Jun 3",
  "Jun 4",
  "Jun 5",
  "Jun 6",
  "Jun 7",
  "Jun 8",
  "Jun 9",
  "Jun 10",
  "Jun 11",
  "Jun 12",
  "Jun 13",
  "Jun 14",
];

export const CHARTS: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Traffic", subtitle: "Last 14 days", icon: "chart-bar" },
    children: [
      {
        type: "chart",
        props: {
          kind: "line",
          labels: DAYS,
          format: "compact",
          series: [
            {
              label: "Visits",
              values: [
                820,
                900,
                870,
                null,
                1010,
                1180,
                1120,
                990,
                1240,
                1310,
                1290,
                1400,
                1380,
                1520,
              ],
              previous: [700, 760, 790, 810, 820, 860, 900, 880, 910, 950, 990, 1010, 1050, 1080],
            },
          ],
          limit: { value: 1450, label: "Capacity" },
          caption: "Dashed line: the previous 14 days.",
        },
      },
      {
        type: "chart",
        props: {
          kind: "area",
          labels: DAYS,
          height: "sm",
          series: [
            { label: "Signups", values: [12, 18, 15, 22, 19, 25, 30, 28, 33, 31, 36, 40, 38, 44] },
            { label: "Trials", values: [8, 9, 11, 10, 14, 13, 15, 17, 16, 19, 21, 20, 23, 25] },
          ],
        },
      },
      {
        type: "chart",
        props: {
          kind: "bar",
          labels: ["Mon", "Tue", "Wed", "Thu", "Fri"],
          format: "currency:USD",
          series: [{ label: "Spend", values: [420, 510, 380, 640, 590] }],
          limit: { value: 600, label: "Daily cap" },
        },
      },
      {
        type: "chart",
        props: {
          kind: "stacked",
          labels: DAYS,
          series: [
            {
              label: "Completed",
              values: [5, 7, 6, 8, 4, 9, 10, 7, 8, 11, 9, 12, 10, 13],
              tone: "success",
            },
            { label: "Canceled", values: [1, 0, 2, 1, 1, 0, 1, 2, 1, 0, 1, 1, 2, 0] },
            { label: "Failed", values: [0, 1, 0, 2, 1, 1, 0, 0, 1, 2, 0, 1, 0, 1], tone: "danger" },
          ],
        },
      },
      {
        type: "chart",
        props: {
          kind: "heatmap",
          labels: DAYS,
          series: [
            { label: "Bash", values: [4, 6, 2, 0, 8, 9, 3, 5, 7, 2, 1, 6, 8, 4] },
            { label: "Edit", values: [9, 7, 8, 6, 5, 4, 8, 9, 10, 7, 6, 8, 9, 11] },
            { label: "Search", values: [2, 1, 0, 3, 2, 4, 1, 0, 2, 3, 1, 2, 4, 3] },
          ],
        },
      },
    ],
  },
};

export const BREAKDOWN_AND_LIST: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Where the budget went", icon: "scale" },
    children: [
      {
        type: "breakdown",
        props: {
          format: "currency:USD",
          items: [
            { label: "Compute", value: 4200 },
            { label: "Storage", value: 1800 },
            { label: "Network", value: 950 },
            { label: "Overage", value: 400, tone: "warning" },
          ],
        },
      },
      {
        type: "breakdown",
        props: {
          variant: "ring",
          items: [
            { label: "Passed", value: 182, tone: "success" },
            { label: "Skipped", value: 14 },
            { label: "Failed", value: 4, tone: "danger" },
          ],
        },
      },
      {
        type: "list",
        props: {
          max: 3,
          items: [
            {
              title: "Ana Souza",
              subtitle: "Web",
              lead: { kind: "rank", value: 1 },
              trailing: { kind: "value", value: 38, format: "number" },
            },
            {
              title: "Leo Park",
              subtitle: "Daemon",
              lead: { kind: "rank", value: 2 },
              trailing: { kind: "delta", value: 4.2, format: "percent" },
            },
            {
              title: "Mia Chen",
              subtitle: "Site",
              lead: { kind: "avatar", value: "Mia Chen" },
              trailing: { kind: "badge", value: "On call", tone: "info" },
            },
            {
              title: "Rui Costa",
              lead: { kind: "dot", tone: "warning" },
              trailing: { kind: "text", value: "Away" },
              href: "https://example.com/rui",
            },
          ],
        },
      },
      {
        type: "list",
        props: {
          variant: "check",
          items: [
            { title: "Write the migration", lead: { kind: "check", value: true } },
            { title: "Backfill old rows", lead: { kind: "check", value: false } },
          ],
        },
      },
    ],
  },
};

export const TIMELINE_AND_GALLERY: TranscriptBlock = {
  block: "v1",
  root: {
    type: "card",
    props: { title: "Release v0.9.0", icon: "release" },
    children: [
      {
        type: "timeline",
        props: {
          variant: "steps",
          entries: [
            { time: "09:10", title: "Build", state: "done", detail: "4m 12s" },
            {
              time: "09:15",
              title: "Integration tests",
              state: "failed",
              detail: "2 failures in sqlite acceptance",
              tag: "retry 1",
            },
            { time: "09:31", title: "Publish", state: "current" },
            { title: "Announce", state: "upcoming" },
          ],
        },
      },
      {
        type: "timeline",
        props: {
          variant: "agenda",
          entries: [
            {
              time: "10:00",
              end: "10:30",
              title: "Release review",
              people: [{ name: "Ana Souza" }, { name: "Leo Park" }],
            },
            { time: "14:00", end: "15:00", title: "Launch stream", tag: "public" },
          ],
        },
      },
      {
        type: "gallery",
        props: {
          columns: 3,
          max: 3,
          items: [
            {
              image: "https://picsum.photos/seed/c1/480/320",
              title: "Hero banner",
              subtitle: "1600×900",
              badge: { label: "Approved", tone: "success" },
            },
            {
              image: "https://picsum.photos/seed/c2/480/320",
              title: "Social card",
              meta: ["1200×630", "PNG"],
            },
            {
              image: "https://picsum.photos/seed/c3/480/320",
              title: "Email header",
              href: "https://example.com/assets/3",
            },
            { image: "https://picsum.photos/seed/c4/480/320", title: "App icon" },
          ],
        },
      },
    ],
  },
};
