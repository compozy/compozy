import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fireEvent, userEvent, waitFor, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import {
  messagedSessionFixture,
  searchedConversationHandlers,
  searchedSessionFixture,
  type SearchableSession,
} from "@/systems/session/mocks";

import { requestSessionFind } from "../../../lib/session-find-request";
import { StabilityThreadHost } from "../../stories/sessions-stability-story-host";

/** Asks for the message before the window mounts, as a result of the palette does. */
function openAt({ session }: SearchableSession, text: string, sequence: number) {
  return async () => {
    requestSessionFind({ sessionId: session.id }, { text, sequence });
    return {};
  };
}

async function matchIs(canvasElement: HTMLElement, count: string) {
  const canvas = within(canvasElement);
  await waitFor(async () => {
    await expect(canvas.getByTestId("session-find-count")).toHaveTextContent(count);
  });
  return canvas;
}

/**
 * The end of a search: the conversation opens at the message, and Find in conversation has the same
 * words with its count and its active match.
 */
const meta: Meta<typeof StabilityThreadHost> = {
  title: "systems/session/components/SessionSearch/Conversation",
  component: StabilityThreadHost,
  tags: ["play-fn"],
  args: { session: searchedSessionFixture.session, height: 720 },
  parameters: {
    layout: "centered",
    ...storybookMswParameters({ session: searchedConversationHandlers(searchedSessionFixture) }),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Opened from a search, at the first message that matches. */
export const OpenedAtMessage: Story = {
  loaders: [openAt(searchedSessionFixture, "gateway timeout", 12)],
  play: async ({ canvasElement }) => {
    await matchIs(canvasElement, "1 of 3");
  },
};

/** The last match: the words are apart in the message, and each one has its mark. */
export const WordsApart: Story = {
  loaders: [openAt(searchedSessionFixture, "gateway timeout", 77)],
  play: async ({ canvasElement }) => {
    await matchIs(canvasElement, "3 of 3");
  },
};

/** The shortcut keeps the exact text search. */
export const ExactText: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByText(/The ping protects people/);
    await userEvent.keyboard("{Meta>}f{/Meta}");
    const field = await canvas.findByTestId("session-find-input");
    const input = field.matches("input") ? field : field.querySelector("input");
    if (!input) throw new Error("The find bar has no text field.");
    await waitFor(() => expect(input).toHaveFocus());
    // User-event does not reach React's change tracking of this controlled field in a browser.
    await fireEvent.input(input, { target: { value: "gateway idle timeout" } });
    await matchIs(canvasElement, "1 match");
  },
};

/** Esc closes Find, and the message stays in view. */
export const FindClosed: Story = {
  ...OpenedAtMessage,
  play: async ({ canvasElement }) => {
    const canvas = await matchIs(canvasElement, "1 of 3");
    await userEvent.click(canvas.getByTestId("session-find-input"));
    await userEvent.keyboard("{Escape}");
    await waitFor(async () => {
      await expect(canvas.queryByTestId("session-find-count")).not.toBeInTheDocument();
    });
  },
};

/** Another session wrote the message that matches, and Find names it. */
export const FromAnotherSession: Story = {
  args: { session: messagedSessionFixture.session },
  parameters: storybookMswParameters({
    session: searchedConversationHandlers(messagedSessionFixture),
  }),
  loaders: [openAt(messagedSessionFixture, "gateway timeout", 340)],
  play: async ({ canvasElement }) => {
    const canvas = await matchIs(canvasElement, "1 of 1");
    await waitFor(async () => {
      await expect(canvas.getByTestId("session-find-match")).toHaveTextContent(
        /^Staging merge gate/
      );
      // The label over the message has the title in full.
      await expect(canvas.getByTitle("Staging merge gate")).toBeVisible();
    });
  },
};
