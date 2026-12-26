import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { ArrowDown, ChevronUp } from "../../../icons";
import { Button } from "../../button";
import { useVirtualList } from "../hooks/use-virtual-list";
import { VirtualList } from "../virtual-list";

interface Note {
  id: string;
  author: string;
  text: string;
}

const AUTHORS = ["Planner", "API worker", "Web worker", "QA runner"];

function notes(from: number, to: number): Note[] {
  return Array.from({ length: to - from }, (_, offset) => {
    const n = from + offset;
    return {
      id: `n${n}`,
      author: AUTHORS[Math.abs(n) % AUTHORS.length] ?? "Planner",
      text:
        n % 3 === 0
          ? `Note ${n}: a longer entry that wraps across two lines so rows measure at different heights.`
          : `Note ${n}`,
    };
  });
}

function NoteRow({ note }: { note: Note }) {
  return (
    <div className="flex flex-col gap-0.5 border-b border-line-soft px-3 py-2">
      <span className="text-micro font-medium text-fg-strong">{note.author}</span>
      <span className="text-meta text-fg">{note.text}</span>
    </div>
  );
}

function FeedDemo({
  listElement,
  pinnedKeys,
}: {
  listElement?: "ol";
  pinnedKeys?: ReadonlySet<string>;
}) {
  const [items, setItems] = useState(() => notes(100, 300));
  const list = useVirtualList({
    items,
    getKey: note => note.id,
    estimateSize: note => (Number(note.id.slice(1)) % 3 === 0 ? 64 : 44),
    initialScroll: "end",
    pinnedKeys,
  });
  const first = Number(items[0]?.id.slice(1) ?? 0);
  const last = Number(items.at(-1)?.id.slice(1) ?? 0);

  return (
    <div className="flex flex-col gap-2">
      <div className="flex gap-2">
        <Button
          onClick={() => setItems(prev => [...prev, ...notes(last + 1, last + 4)])}
          size="xs"
          type="button"
          variant="secondary"
        >
          Append 3
        </Button>
        <Button
          onClick={() => list.scrollToKey("n150")}
          size="xs"
          type="button"
          variant="secondary"
        >
          Jump to note 150
        </Button>
      </div>
      <div className="relative flex h-80 flex-col rounded-md border border-line">
        <VirtualList
          aria-label="Notes"
          className="flex-1"
          header={
            first > 0 ? (
              <div className="flex justify-center py-2">
                <Button
                  onClick={() => setItems(prev => [...notes(first - 20, first), ...prev])}
                  size="xs"
                  type="button"
                  variant="secondary"
                >
                  <ChevronUp aria-hidden="true" className="size-3.5" />
                  Load older
                </Button>
              </div>
            ) : null
          }
          list={list}
          listElement={listElement}
          renderItem={note => <NoteRow note={note} />}
        />
        {!list.isAtEnd && list.newBelowCount > 0 ? (
          <div className="pointer-events-none absolute inset-x-3 bottom-3 flex justify-center">
            <Button
              className="pointer-events-auto rounded-pill shadow-pop"
              onClick={list.scrollToEnd}
              size="xs"
              type="button"
              variant="primary"
            >
              <ArrowDown aria-hidden="true" className="size-3.5" />
              <span className="tabular-nums">{list.newBelowCount} new</span>
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}

const meta: Meta = {
  title: "components/custom/VirtualList",
  component: VirtualList,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "A windowed, measured vertical list driven by `useVirtualList`. Only rows near the viewport mount. Prepended rows keep the view in place, appended rows follow the end only while the viewport is there (otherwise they count as `newBelowCount`), and `scrollToKey` jumps to one row.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[420px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Feed: Story = {
  render: () => <FeedDemo />,
};

export const OrderedFeed: Story = {
  render: () => <FeedDemo listElement="ol" />,
};

export const JumpToKey: Story = {
  tags: ["play-fn"],
  render: () => <FeedDemo />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Jump to note 150" }));
    await waitFor(() =>
      expect(canvas.getByText("Note 150: a longer entry", { exact: false })).toBeVisible()
    );
  },
};

export const RetainedNote: Story = {
  tags: ["play-fn"],
  render: () => <FeedDemo pinnedKeys={new Set(["n100"])} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await waitFor(() => expect(canvas.getByText("Note 299")).toBeInTheDocument());
    await expect(canvas.getByText("Note 100")).toBeInTheDocument();
    await expect(canvas.queryByText("Note 101")).not.toBeInTheDocument();
  },
};
