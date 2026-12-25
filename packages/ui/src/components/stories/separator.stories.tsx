import type { Meta, StoryObj } from "@storybook/react-vite";

import { Button } from "../button";
import { Separator } from "../separator";

const meta: Meta<typeof Separator> = {
  title: "components/ui/Separator",
  component: Separator,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component: "Structural divider available in horizontal and vertical orientations.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[360px] bg-background p-4 text-foreground">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {},
  render: () => (
    <div className="flex flex-col gap-3">
      <span className="text-sm text-muted-foreground">Above</span>
      <Separator />
      <span className="text-sm text-muted-foreground">Below</span>
    </div>
  ),
};

export const Vertical: Story = {
  args: {},
  render: () => (
    <div className="flex h-12 items-center gap-3">
      <span className="text-sm text-muted-foreground">Left</span>
      <Separator orientation="vertical" />
      <span className="text-sm text-muted-foreground">Right</span>
    </div>
  ),
};

export const WithLabel: Story = {
  args: {},
  render: () => (
    <div className="flex flex-col gap-3">
      <span className="text-sm text-muted-foreground">Earlier</span>
      <Separator label="Replies" />
      <span className="text-sm text-muted-foreground">Later</span>
    </div>
  ),
};

export const AccentLabel: Story = {
  args: {},
  render: () => (
    <div className="flex flex-col gap-3">
      <span className="text-sm text-muted-foreground">Read</span>
      <Separator label="New" tone="brand" />
      <span className="text-sm text-muted-foreground">Unread</span>
    </div>
  ),
};

/** With `aria-label` the divider is a named group, so the action in the label stays reachable. */
export const NamedWithAction: Story = {
  args: {},
  render: () => (
    <div className="flex flex-col gap-3">
      <span className="text-sm text-muted-foreground">Earlier</span>
      <Separator
        aria-label="Forked from Ship checkout"
        label={
          <Button className="h-auto px-0" size="xs" type="button" variant="link">
            Forked from Ship checkout
          </Button>
        }
        labelClassName="flex min-w-0 normal-case tracking-normal"
      />
      <span className="text-sm text-muted-foreground">Later</span>
    </div>
  ),
};
