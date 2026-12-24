import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";
import {
  searchFixturePreview,
  searchSessionFixtures,
  sessionSearchTalkFixtures,
} from "@/systems/session/mocks";

import {
  sessionSearchListView,
  sessionSearchMessageView,
  sessionSearchTargetView,
  type SessionSearchResultView,
} from "../../../lib/session-search-row";
import {
  SessionSearchPreview,
  type SessionSearchPreviewProps,
  type SessionSearchPreviewState,
} from "../session-search-preview";

const WORDS = "gateway timeout";
const ANSWER = searchSessionFixtures(sessionSearchTalkFixtures, WORDS);

/** The part of a conversation, at one of its messages. */
function previewAt(
  sessionId: string,
  sequence: number | null,
  text: string
): SessionSearchPreviewState {
  const { messages, matches, match_offset, match_count } = searchFixturePreview(
    sessionSearchTalkFixtures,
    {
      sessionId,
      sequence,
      text,
    }
  );
  const at = matches.findIndex(match => match.sequence === sequence);
  return {
    status: "ready",
    messages,
    needles: text === "" ? [] : text.split(" "),
    sequence,
    position: at < 0 ? null : match_offset + at + 1,
    matchCount: match_count,
    first: match_offset + at <= 0,
    stepped: false,
    ...(matches.length > 1 ? { next: fn(), previous: fn() } : {}),
  };
}

function messageOf(sessionId: string): SessionSearchResultView {
  const row = ANSWER.messages.find(({ session }) => session.id === sessionId);
  if (row === undefined) throw new Error(`No message result for ${sessionId}`);
  return sessionSearchMessageView(row);
}

function usedBy(sessionId: string, text: string): SessionSearchResultView {
  const { targets, query } = searchSessionFixtures(sessionSearchTalkFixtures, text);
  const row = targets.find(({ session }) => session.id === sessionId);
  if (row === undefined) throw new Error(`No file or command result for ${sessionId}`);
  return sessionSearchTargetView(row, query);
}

function listed(sessionId: string): SessionSearchResultView {
  const entry = sessionSearchTalkFixtures.find(({ session }) => session.id === sessionId);
  if (entry === undefined) throw new Error(`No session ${sessionId}`);
  return sessionSearchListView(entry.session);
}

function PreviewFrame(props: SessionSearchPreviewProps) {
  return (
    <CenteredSurface>
      <div className="h-[460px] w-[764px] border border-line bg-canvas">
        <SessionSearchPreview {...props} />
      </div>
    </CenteredSurface>
  );
}

/** The conversation beside the results of a session search. */
const meta: Meta<typeof PreviewFrame> = {
  title: "systems/session/components/SessionSearch/Preview",
  component: PreviewFrame,
  parameters: { layout: "centered" },
  args: {
    place: "worqio-platform",
    preview: previewAt("search-websocket", 12, WORDS),
    result: messageOf("search-websocket"),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** At the first of three matches. */
export const AtMatch: Story = {};

/** The match is in a child session, so the head names the child. */
export const InChildSession: Story = {
  args: {
    preview: previewAt("search-batch-labels", 66, WORDS),
    result: messageOf("search-batch"),
  },
};

/** Another session wrote the message. */
export const FromAnotherSession: Story = {
  args: {
    place: "compozy",
    preview: previewAt("search-merge", 340, WORDS),
    result: messageOf("search-merge"),
  },
};

/** A file that the session changed, over the messages around its last use. */
export const FileUsed: Story = {
  args: {
    preview: previewAt("search-websocket", 60, ""),
    result: usedBy("search-websocket", "file:Caddyfile"),
  },
};

/** Without a text: the last messages of the session. */
export const LastMessages: Story = {
  args: {
    preview: previewAt("search-migration", null, ""),
    result: listed("search-migration"),
  },
};

/** The first read is on its way. */
export const Loading: Story = {
  args: { preview: { ...previewAt("search-websocket", 12, WORDS), status: "loading" } },
};

/** The message left the session after the search found it. */
export const Gone: Story = {
  args: { preview: { ...previewAt("search-websocket", 12, WORDS), status: "gone" } },
};
