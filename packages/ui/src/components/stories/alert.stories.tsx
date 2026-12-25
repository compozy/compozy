import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, within } from "storybook/test";

import { TriangleAlertIcon } from "../../icons";
import {
  Alert,
  AlertAction,
  AlertActions,
  AlertDescription,
  AlertMeta,
  AlertTitle,
} from "../alert";
import { Button } from "../button";
import { Eyebrow } from "../custom/eyebrow";
import { MonoId } from "../custom/mono-id";

const meta: Meta<typeof Alert> = {
  title: "components/ui/Alert",
  component: Alert,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Static notification surface with title, description, optional icon, and action.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] max-w-[calc(100dvw-2rem)] bg-background p-4 text-foreground">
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
    <Alert>
      <AlertTitle>Session paused</AlertTitle>
      <AlertDescription>
        The orchestrator halted execution; resume to continue from the last checkpoint.
      </AlertDescription>
    </Alert>
  ),
};

export const Danger: Story = {
  args: {},
  render: () => (
    <Alert variant="destructive">
      <TriangleAlertIcon />
      <AlertTitle>Connection lost</AlertTitle>
      <AlertDescription>
        The daemon did not respond within 30 seconds. Check that it is running locally.
      </AlertDescription>
      <AlertAction>
        <Button size="sm" variant="outline">
          Retry
        </Button>
      </AlertAction>
    </Alert>
  ),
};

export const Warning: Story = {
  args: {},
  render: () => (
    <Alert variant="warning" role="status">
      <TriangleAlertIcon />
      <AlertTitle>Restart required</AlertTitle>
      <AlertDescription>Changes saved. Restart the daemon to apply them.</AlertDescription>
    </Alert>
  ),
};

/** English punctuation follows the sentence even when the surrounding alert reads right to left. */
export const RightToLeft: Story = {
  tags: ["play-fn"],
  render: () => (
    <Alert className="max-w-80" dir="rtl" variant="destructive">
      <TriangleAlertIcon />
      <AlertTitle>Connection lost.</AlertTitle>
      <AlertDescription>The daemon did not respond within 30 seconds.</AlertDescription>
      <AlertAction>
        <Button size="sm" variant="outline">
          Retry
        </Button>
      </AlertAction>
    </Alert>
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    for (const line of [
      canvas.getByText("Connection lost."),
      canvas.getByText("The daemon did not respond within 30 seconds."),
    ]) {
      const text = line.firstChild;
      if (!(text instanceof Text)) throw new Error("Expected a text node in the alert");
      const period = line.ownerDocument.createRange();
      period.setStart(text, text.length - 1);
      period.setEnd(text, text.length);
      const inset = line.getBoundingClientRect().right - period.getBoundingClientRect().right;
      await expect(Math.abs(inset)).toBeLessThan(2);
    }
  },
};

export const Success: Story = {
  args: {},
  render: () => (
    <Alert variant="success" role="status">
      <AlertTitle>Deploy complete</AlertTitle>
      <AlertDescription>All services are reporting healthy.</AlertDescription>
    </Alert>
  ),
};

export const Info: Story = {
  args: {},
  render: () => (
    <Alert variant="info" role="status">
      <AlertTitle>Maintenance scheduled</AlertTitle>
      <AlertDescription>Daemon will restart automatically in 15 minutes.</AlertDescription>
    </Alert>
  ),
};

export const Accent: Story = {
  args: {},
  render: () => (
    <Alert variant="brand" role="status">
      <AlertTitle>New agent available</AlertTitle>
      <AlertDescription>claude-opus-4-7 is ready to install.</AlertDescription>
    </Alert>
  ),
};

const TONES = ["default", "destructive", "warning", "success", "info", "brand"] as const;

/** Each button keeps its shape on each tone: quiet buttons and disabled buttons show an edge. */
export const ActionsOnEveryTone: Story = {
  args: {},
  render: () => (
    <div className="flex flex-col gap-3">
      {TONES.map(tone => (
        <Alert key={tone} role="status" variant={tone}>
          <TriangleAlertIcon />
          <AlertTitle>The project setup did not finish</AlertTitle>
          <AlertDescription>One step returned an error. Run it again to continue.</AlertDescription>
          <AlertActions>
            <Button size="sm" variant="ghost">
              Dismiss
            </Button>
            <Button size="sm" variant="outline">
              Details
            </Button>
            <Button disabled size="sm">
              Save
            </Button>
            <Button size="sm" variant="secondary">
              Retry
            </Button>
          </AlertActions>
        </Alert>
      ))}
    </div>
  ),
};

export const WithMetaAndActions: Story = {
  args: {},
  render: () => (
    <Alert variant="warning" role="status">
      <TriangleAlertIcon />
      <AlertTitle>Provider missing</AlertTitle>
      <AlertDescription>
        This session was started with a provider that is no longer visible.
      </AlertDescription>
      <AlertMeta>
        <span className="inline-flex items-center gap-x-1.5">
          <Eyebrow>session</Eyebrow>
          <MonoId value="sess_123" />
        </span>
        <span className="inline-flex items-center gap-x-1.5">
          <Eyebrow>agent</Eyebrow>
          <MonoId value="claude-code" />
        </span>
      </AlertMeta>
      <AlertActions>
        <Button size="sm" variant="ghost">
          Dismiss
        </Button>
        <Button size="sm" variant="neutral">
          Retry
        </Button>
      </AlertActions>
    </Alert>
  ),
};
