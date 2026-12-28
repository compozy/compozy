import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, within } from "storybook/test";

import { SessionDeriveContext } from "../../contexts/session-derive-context-value";
import { SessionForkContext } from "../../contexts/session-fork-context-value";
import { SessionSameSetupContext } from "../../contexts/session-same-setup-context-value";
import { SessionSidebar } from "../session-sidebar";
import sidebarMeta, { ProvenanceThreads } from "./session-sidebar.stories";

const meta: Meta<typeof SessionSidebar> = {
  ...sidebarMeta,
  title: "systems/session/components/SessionSidebar/RowMenu",
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * New from this ▸ on a row (#1769): Continue and Fork carry the conversation; New session with same
 * setup, after a separator, starts an empty session with this session's setup.
 */
export const NewFromThisMenu: Story = {
  tags: ["play-fn"],
  args: ProvenanceThreads.args,
  decorators: [
    Story => (
      <SessionDeriveContext value={fn()}>
        <SessionForkContext value={fn()}>
          <SessionSameSetupContext value={fn()}>
            <Story />
          </SessionSameSetupContext>
        </SessionForkContext>
      </SessionDeriveContext>
    ),
  ],
  play: async ({ canvasElement }) => {
    const user = userEvent.setup();
    await user.click(within(canvasElement).getByTestId("session-row-actions-sess-migration"));
    const body = within(canvasElement.ownerDocument.body);
    await user.click(await body.findByTestId("session-row-derive-sess-migration"));
    await expect(
      await body.findByRole("menuitem", { name: "New session with same setup" })
    ).toBeVisible();
  },
};

export const MarkFamilySeen: Story = {
  tags: ["play-fn"],
  args: {
    ...ProvenanceThreads.args,
    sessions: ProvenanceThreads.args!.sessions!.map(row =>
      row.id === "sess-migration"
        ? {
            ...row,
            children: { total: 2, needs_you: 1, waiting: 1, working: 0, done: 0, in_review: 0 },
          }
        : row
    ),
    sessionActions: { ...ProvenanceThreads.args!.sessionActions!, onMarkFamilySeen: fn() },
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(within(canvasElement).getByTestId("session-row-actions-sess-migration"));
    const body = within(canvasElement.ownerDocument.body);
    await expect(
      await body.findByTestId("session-row-mark-family-seen-sess-migration")
    ).toBeVisible();
  },
};
