import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { fn } from "storybook/test";

import { Globe } from "@compozy/ui/icons";
import { storyWorkspaceIds } from "@/storybook/fintech-scenario";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import {
  browserWindowHead,
  BrowserWindowApp,
  type BrowserJournalEntry,
  type BrowserTab,
} from "@/systems/browser";
import { browserPages } from "@/systems/browser/mocks/browser-tabs";
import {
  browserTabFixture,
  browserTabPageFixture,
} from "@/systems/browser/mocks/browser-wire-fixtures";
import { OsWindowSurface } from "../../../components/os-window-surface";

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

function pageTab(
  { id, title, url, icon, group }: (typeof browserPages)[keyof typeof browserPages],
  fields: Partial<BrowserTab> = {}
) {
  return browserTabFixture({
    tab_id: "brw_" + id,
    title,
    url,
    favicon_url: icon,
    group,
    viewer: { can_close: true, can_drive: true, driving: false },
    ...fields,
  });
}

const agent = { session_id: "checkout", label: "Checkout reviewer" };
/** Two subagents browse in the background. The dev server of the page on screen stopped. */
const groupTabs = [
  pageTab(browserPages.maps, { pinned: true }),
  pageTab(browserPages.mine, {
    position: 1,
    load_error: { code: "net::ERR_CONNECTION_REFUSED", url: browserPages.mine.url },
  }),
  pageTab(browserPages.tour, { position: 2, audible: true }),
  pageTab(browserPages.stripe, { use: { acting: [agent] } }),
  pageTab(browserPages.confirm, { position: 1, state: "dormant" }),
  pageTab(browserPages.contrast),
  pageTab(browserPages.radio, { position: 1, state: "dormant" }),
];
const groupHandlers = storybookMswParameters({
  browser: [
    compozyApiMock.get("/api/workspaces/{workspace_id}/browsers", ({ request }) => {
      const closed = new URL(request.url).searchParams.get("closed") === "true";
      return HttpResponse.json(browserTabPageFixture(closed ? [] : groupTabs));
    }),
    compozyApiMock.get("/api/workspaces/{workspace_id}/browsers/{tab_id}", ({ params }) =>
      HttpResponse.json(groupTabs.find(page => page.tab_id === params.tab_id) ?? tab)
    ),
  ],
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
      <OsWindowSurface
        className="h-screen"
        title="Browser"
        glyph={<Globe />}
        headClassName={browserWindowHead}
        onClose={fn()}
      >
        <Story />
      </OsWindowSurface>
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
export const Groups: Story = {
  args: {
    mode: "tab",
    tabId: "brw_mine",
    readOnly: false,
    focused: true,
    visible: true,
    onNewTab: fn(),
    onSelectTab: fn(),
    onCloseTabs: fn(),
    onOpenInSplit: fn(),
  },
  parameters: groupHandlers,
};
export const GroupsOnStart: Story = {
  args: { ...Groups.args, mode: "start", tabId: undefined },
  parameters: groupHandlers,
};
/** An agent drives the page on screen. Another window shows its frames. */
export const AgentHasControl: Story = {
  args: { ...Groups.args, tabId: "brw_stripe" },
  parameters: storybookMswParameters({
    browser: [
      compozyApiMock.get("/api/workspaces/{workspace_id}/browsers", () =>
        HttpResponse.json(browserTabPageFixture(groupTabs))
      ),
      compozyApiMock.get("/api/workspaces/{workspace_id}/browsers/{tab_id}", () =>
        HttpResponse.json(
          pageTab(browserPages.stripe, {
            use: { acting: [agent] },
            control: { ...tab.control, owner: "agent:" + agent.session_id },
            vault_tainted: false,
          })
        )
      ),
      compozyApiMock.get("/api/workspaces/{workspace_id}/browsers/{tab_id}/downloads", () =>
        HttpResponse.json({
          downloads: [
            { filename: "orders.csv", download_id: "orders", size: 24_310, state: "ready" },
          ],
        })
      ),
      compozyApiMock.post("/api/workspaces/{workspace_id}/browsers/{tab_id}/attach-ticket", () =>
        HttpResponse.json(
          { code: "browser_tab_shown_elsewhere", message: "Another window shows this tab." },
          { status: 409 }
        )
      ),
    ],
  }),
};
export const Journal: Story = { args: { mode: "journal" } };
