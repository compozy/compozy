import type { Meta, StoryObj } from "@storybook/react-vite";

import { PageContent } from "../page-content";

const meta: Meta<typeof PageContent> = {
  title: "components/custom/PageContent",
  component: PageContent,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Canonical main-pane content container — `max-w-content-max` and one gutter that follows the window width (36px, 24px, 16px). ListingPage composes this so every route shares it. Route identity lives in the OS window head (Topbar), not in the body.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="@container/window flex h-[360px] w-full flex-col overflow-y-auto border border-line bg-background">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Listing: Story = {
  render: () => (
    <PageContent density="listing">
      <p className="text-card-title font-semibold text-fg-strong">Page content</p>
      <p className="text-small-body text-muted-foreground">Horizontal inset matches ListingPage.</p>
    </PageContent>
  ),
};

export const Comfortable: Story = {
  render: () => (
    <PageContent density="comfortable">
      <p className="text-card-title font-semibold text-fg-strong">Comfortable</p>
      <p className="text-small-body text-muted-foreground">
        Same gutter; the vertical gap and padding differ by density.
      </p>
    </PageContent>
  ),
};

/** Phone width: the page keeps a 16px gutter, so the content gets the room. */
export const NarrowWindow: Story = {
  render: () => (
    <div className="@container/window w-[390px] border-r border-line">
      <PageContent density="listing">
        <p className="text-card-title font-semibold text-fg-strong">Page content</p>
        <p className="text-small-body text-muted-foreground">
          The same inset for a listing, a detail page and a settings page.
        </p>
      </PageContent>
    </div>
  ),
};
