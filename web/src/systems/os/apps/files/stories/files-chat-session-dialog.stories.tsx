import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse, delay } from "msw";
import { expect, fn, userEvent, within } from "storybook/test";

import { storyWorkspaceIds } from "@/storybook/fintech-scenario";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import {
  createSessionCreateStore,
  SessionCreateProvider,
  type SessionPayload,
} from "@/systems/session";
import { sessionFixtures } from "@/systems/session/mocks";

import { FilesChatSessionDialog } from "../files-chat-session-dialog";

const STORE = createSessionCreateStore();

/** The daemon always names the type of a session, and only a public one takes a prompt. */
const SESSIONS = sessionFixtures.map((session): SessionPayload => ({ ...session, type: "user" }));

const sessionsHandler = compozyApiMock.get("/api/sessions", ({ request }) => {
  const workspace = new URL(request.url).searchParams.get("workspace_id");
  const sessions = SESSIONS.filter(session => session.workspace_id === workspace);
  return HttpResponse.json({
    sessions,
    page: { has_more: false, limit: 100, total: sessions.length },
  });
});

/** Add to chat with no session at hand: the recent sessions of the file's root, or a new one. */
const meta = {
  title: "systems/os/components/FilesChatSessionDialog",
  component: FilesChatSessionDialog,
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({ session: [sessionsHandler] }),
  },
  args: {
    reference: {
      root: { kind: "workspace", workspaceId: storyWorkspaceIds.hq },
      path: "docs/guide.md",
    },
    computerId: "local",
    onChoose: fn(),
    onCreated: fn(),
    onClose: fn(),
  },
  decorators: [
    Story => (
      <SessionCreateProvider store={STORE}>
        <div className="h-screen bg-canvas">
          <Story />
        </div>
      </SessionCreateProvider>
    ),
  ],
} satisfies Meta<typeof FilesChatSessionDialog>;

export default meta;
type Story = StoryObj<typeof meta>;

const dialog = (canvasElement: HTMLElement) => within(canvasElement.ownerDocument.body);

export const RecentSessions: Story = {};

export const RecentSessionsLight: Story = { globals: { theme: "light" } };

/** A search without a result keeps New session in reach. */
export const NoMatch: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const body = dialog(canvasElement);
    await userEvent.type(await body.findByRole("combobox"), "no session has this name");
    await expect(await body.findByTestId("files-chat-new-session")).toBeVisible();
  },
};

export const Empty: Story = {
  args: {
    reference: { root: { kind: "workspace", workspaceId: "ws_without_sessions" }, path: "a.ts" },
  },
};

export const Loading: Story = {
  parameters: storybookMswParameters({
    session: [
      compozyApiMock.get("/api/sessions", async () => {
        await delay("infinite");
        return HttpResponse.json({ error: "never" }, { status: 503 });
      }),
    ],
  }),
};

export const Failed: Story = {
  parameters: storybookMswParameters({
    session: [
      compozyApiMock.get("/api/sessions", () =>
        HttpResponse.json({ error: "unavailable" }, { status: 503 })
      ),
    ],
  }),
};
