import type { Meta, StoryObj } from "@storybook/react-vite";

import { ListGroup } from "../custom/list-group";
import { MetadataList } from "../custom/metadata-list";
import { MetadataTile } from "../custom/metadata-tile";
import { Metric } from "../custom/metric";
import { Button } from "../button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "../card";

const meta: Meta<typeof Card> = {
  title: "components/ui/Card",
  component: Card,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component: "Surface container with header, content, footer, and action slots.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[420px] max-w-[100vw] bg-background p-4 text-foreground">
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
    <Card>
      <CardHeader>
        <CardTitle>Session summary</CardTitle>
        <CardDescription>
          A composed card showing the full header / content / footer surface.
        </CardDescription>
        <CardAction>
          <Button size="sm" variant="outline">
            View
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        <p className="text-muted-foreground">
          Agents completed 12 steps with 3 retries and 0 manual interruptions.
        </p>
      </CardContent>
      <CardFooter>
        <span className="text-xs text-muted-foreground">session / primary</span>
      </CardFooter>
    </Card>
  ),
};

export const Small: Story = {
  args: {},
  render: () => (
    <Card size="sm">
      <CardHeader>
        <CardTitle>Compact tile</CardTitle>
        <CardDescription>Denser spacing for list-adjacent surfaces.</CardDescription>
      </CardHeader>
      <CardContent>
        <p className="text-muted-foreground">Useful for sidebars and inline summaries.</p>
      </CardContent>
    </Card>
  ),
};

export const Selected: Story = {
  name: "Selected",
  args: {},
  render: () => (
    <div className="flex flex-col gap-3">
      <Card size="sm" className="bg-selected shadow-inset-strong">
        <CardHeader>
          <CardTitle>Agent · claude-sonnet</CardTitle>
          <CardDescription>Selected — neutral `selected` fill + inset rim.</CardDescription>
        </CardHeader>
        <CardContent>
          <p className="text-muted-foreground">
            The selected surface reads via fill + inset, never a decorative accent bar.
          </p>
        </CardContent>
      </Card>
      <Card size="sm">
        <CardHeader>
          <CardTitle>Agent · codex</CardTitle>
          <CardDescription>Idle, last activity 4m ago.</CardDescription>
        </CardHeader>
        <CardContent>
          <p className="text-muted-foreground">Unselected cards stay fully neutral.</p>
        </CardContent>
      </Card>
    </div>
  ),
};

export const NarrowInventory: Story = {
  render: () => (
    <div className="flex w-64 max-w-full flex-col gap-3">
      <Card>
        <CardHeader>
          <CardTitle>internationalization-platform</CardTitle>
          <CardDescription>teams/customer-experience/workspace</CardDescription>
          <CardAction>
            <Button size="sm" variant="outline">
              Open
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          <MetadataList>
            <MetadataList.Row label="Revision">a64a77b953763ffacb191cce18e05472</MetadataList.Row>
            <MetadataList.Row label="Provider">Claude Code</MetadataList.Row>
          </MetadataList>
        </CardContent>
      </Card>
      <ListGroup
        label="Recently updated projects"
        count={12}
        actions={
          <Button size="sm" variant="ghost">
            View all
          </Button>
        }
      >
        <MetadataTile
          label="Branch"
          value="feature/internationalization-settings"
          detail="2 commits behind main"
        />
      </ListGroup>
      <Metric
        label="Tokens used"
        value="1,250,320"
        detail="of 2,000,000 tokens"
        subtext="Includes all sessions from the last 30 days"
      />
    </div>
  ),
};
