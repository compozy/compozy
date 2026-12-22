import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { fn } from "storybook/test";

import { Topbar, TopbarSlotProvider } from "@compozy/ui";
import { storyWorkspaceIds } from "@/storybook/fintech-scenario";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { BrowserWindowApp, type BrowserJournalEntry } from "@/systems/browser";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";

const tab = browserTabFixture({
  tab_id: "brw_4182",
  browser_profile: "default",
  title: "Northstar Pay · Checkout",
  url: "https://checkout.northstar.example/orders/4182",
  control: { owner: "unclaimed", epoch: 1, annotating: false, devtools: false, draining: false },
  pending_dialog: null,
  pending_file_choosers: [],
  runtime: "headless",
  vault_tainted: true,
  viewport: { mode: "fill", width: 1280, height: 800 },
});

const entry: BrowserJournalEntry = {
  id: "journal_4182",
  kind: "navigate",
  tab_id: tab.tab_id,
  url: tab.url,
  created_at: "2026-12-18T16:21:00Z",
  summary: "Opened checkout for order 4182",
  artifact_id: "",
};

const meta = {
  title: "systems/browser/routes/Browser",
  component: BrowserWindowApp,
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({
      browser: [
        compozyApiMock.get("/api/workspaces/{workspace_id}/browsers", () =>
          HttpResponse.json(browserTabPageFixture([tab]))
        ),
        compozyApiMock.get("/api/workspaces/{workspace_id}/browser-journal", ({ request }) => {
          const filters = new URL(request.url).searchParams;
          const kind = filters.get("kind");
          const since = filters.get("since");
          const until = filters.get("until");
          const visible =
            (!kind || kind === entry.kind) &&
            (!since || Date.parse(since) <= Date.parse(entry.created_at)) &&
            (!until || Date.parse(until) >= Date.parse(entry.created_at));
          return HttpResponse.json({ entries: visible ? [entry] : [], next_cursor: "" });
        }),
        compozyApiMock.get("/api/workspaces/{workspace_id}/browsers/{tab_id}", () =>
          HttpResponse.json(tab)
        ),
        compozyApiMock.post("/api/workspaces/{workspace_id}/browsers/{tab_id}/attach-ticket", () =>
          HttpResponse.json(
            { code: "permission_denied", message: "Vault protected" },
            { status: 403 }
          )
        ),
      ],
    }),
  },
  decorators: [
    Story => (
      <TopbarSlotProvider>
        <div className="flex h-screen flex-col overflow-hidden bg-canvas">
          <Topbar title="Browser" />
          <Story />
        </div>
      </TopbarSlotProvider>
    ),
  ],
  args: {
    workspaceId: storyWorkspaceIds.hq,
    readOnly: true,
    onOpenTab: fn(),
    onOpenStart: fn(),
    onOpenJournal: fn(),
    onOpenSession: fn(),
    onOpenVault: fn(),
    onOpenSettings: fn(),
  },
} satisfies Meta<typeof BrowserWindowApp>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Start: Story = { args: { mode: "start" } };
export const Empty: Story = {
  args: { mode: "start" },
  parameters: storybookMswParameters({ browser: [] }),
};
export const Tab: Story = { args: { mode: "tab", tabId: tab.tab_id } };
export const Journal: Story = { args: { mode: "journal" } };
