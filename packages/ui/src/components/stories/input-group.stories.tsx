import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import {
  ArrowUp,
  Bot,
  CommandIcon,
  FolderIcon,
  MailIcon,
  Paperclip,
  SearchIcon,
} from "../../icons";
import { Button } from "../button";
import { Checkbox } from "../checkbox";
import { SearchInput } from "../custom/search-input";
import { UIProvider } from "../custom/ui-provider";
import { Field, FieldDescription, FieldError, FieldLabel } from "../field";
import { Input } from "../input";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  InputGroupText,
  InputGroupTextarea,
} from "../input-group";
import { Kbd } from "../kbd";
import { Label } from "../label";
import { NativeSelect, NativeSelectOption } from "../native-select";
import { RadioGroup, RadioGroupItem } from "../radio-group";
import { Slider } from "../slider";
import { Switch } from "../switch";
import { ToggleGroup, ToggleGroupItem } from "../toggle-group";

const meta: Meta<typeof InputGroup> = {
  title: "components/ui/InputGroup",
  component: InputGroup,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Composed text input with inline and block addons. Compose Input, Button, and Textarea slots to build search, unit, and multi-line controls.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const WithLabelAndHelper: Story = {
  args: {},
  render: () => (
    <div className="w-88">
      <Field>
        <FieldLabel htmlFor="input-group-email">Email</FieldLabel>
        <InputGroup>
          <InputGroupAddon>
            <MailIcon />
          </InputGroupAddon>
          <InputGroupInput id="input-group-email" type="email" placeholder="you@example.com" />
        </InputGroup>
        <FieldDescription>We only use this address for workspace invites.</FieldDescription>
      </Field>
    </div>
  ),
};

export const ErrorState: Story = {
  args: {},
  render: () => (
    <div className="w-88">
      <Field data-invalid>
        <FieldLabel htmlFor="input-group-invalid">Email</FieldLabel>
        <InputGroup>
          <InputGroupAddon>
            <MailIcon />
          </InputGroupAddon>
          <InputGroupInput
            id="input-group-invalid"
            type="email"
            aria-invalid
            aria-describedby="input-group-error"
            defaultValue="not-an-email"
          />
        </InputGroup>
        <FieldError id="input-group-error">Enter a valid email address.</FieldError>
      </Field>
    </div>
  ),
};

export const WithTrailingShortcut: Story = {
  args: {},
  render: () => (
    <div className="w-88">
      <Label htmlFor="input-group-search" className="sr-only">
        Search sessions
      </Label>
      <InputGroup>
        <InputGroupAddon>
          <SearchIcon />
        </InputGroupAddon>
        <InputGroupInput id="input-group-search" placeholder="Search sessions" />
        <InputGroupAddon align="inline-end">
          <Kbd>
            <CommandIcon />K
          </Kbd>
        </InputGroupAddon>
      </InputGroup>
    </div>
  ),
};

export const TextareaWithActions: Story = {
  args: {},
  render: () => (
    <div className="w-md">
      <Field>
        <FieldLabel htmlFor="input-group-prompt">Prompt</FieldLabel>
        <InputGroup>
          <InputGroupTextarea
            id="input-group-prompt"
            placeholder="Describe what the agent should do..."
            defaultValue="Summarize the last 10 events and recommend a next step."
          />
          <InputGroupAddon align="block-end">
            <InputGroupText>2 attachments</InputGroupText>
            <InputGroupButton size="sm" variant="outline" className="ml-auto">
              Send
            </InputGroupButton>
          </InputGroupAddon>
        </InputGroup>
        <FieldDescription>Press ⌘⏎ to submit or continue typing to refine.</FieldDescription>
      </Field>
    </div>
  ),
};

/**
 * Chat composer: canvas card, quiet tools, round inverted send. Focus lifts the card.
 * Icon-only tools are the 28 px `tool-icon` square; a tool with a label or count is
 * the padded `tool` pill at the same height, so every control shares one edge.
 */
export const Composer: Story = {
  args: {},
  render: () => (
    <div className="w-xl">
      <InputGroup variant="composer">
        <InputGroupTextarea aria-label="Message" placeholder="Message the agent..." rows={1} />
        <InputGroupAddon align="block-end">
          <InputGroupButton size="tool">
            <Bot />
            codex · high
          </InputGroupButton>
          <InputGroupButton size="tool-icon" aria-label="Project folder">
            <FolderIcon />
          </InputGroupButton>
          <InputGroupButton size="tool-icon" aria-label="Attach files">
            <Paperclip />
          </InputGroupButton>
          <InputGroupButton size="send" aria-label="Send message">
            <ArrowUp />
          </InputGroupButton>
        </InputGroupAddon>
      </InputGroup>
    </div>
  ),
};

/** Tab through the controls to compare focus, validation and disabled feedback. */
export const FormFeedback: Story = {
  render: () => (
    <div className="grid w-80 max-w-full gap-4">
      <SearchInput aria-label="Search projects" defaultValue="Design" />
      <Field data-invalid>
        <FieldLabel htmlFor="feedback-email">Email</FieldLabel>
        <InputGroup>
          <InputGroupAddon>
            <MailIcon />
          </InputGroupAddon>
          <InputGroupInput
            id="feedback-email"
            type="email"
            defaultValue="alex@"
            aria-invalid
            aria-describedby="feedback-error"
          />
        </InputGroup>
        <FieldError id="feedback-error">Enter a valid email address.</FieldError>
      </Field>
      <Input aria-label="Workspace" defaultValue="Design team" disabled />
      <NativeSelect aria-label="Delivery schedule" className="w-full" disabled>
        <NativeSelectOption>Weekly digest</NativeSelectOption>
      </NativeSelect>
      <div className="flex items-center justify-between">
        <Label htmlFor="feedback-alerts">Notifications</Label>
        <Switch id="feedback-alerts" defaultChecked />
      </div>
      <div className="flex items-center gap-3">
        <Checkbox id="feedback-all" indeterminate disabled />
        <Label htmlFor="feedback-all">All projects</Label>
        <Checkbox id="feedback-owned" defaultChecked />
        <Label htmlFor="feedback-owned">My projects</Label>
      </div>
      <RadioGroup aria-label="Activity" defaultValue="all" className="flex gap-3">
        <RadioGroupItem id="feedback-all-events" value="all" />
        <Label htmlFor="feedback-all-events">All activity</Label>
        <RadioGroupItem id="feedback-mentions" value="mentions" />
        <Label htmlFor="feedback-mentions">Mentions</Label>
      </RadioGroup>
      <Slider aria-label="Volume" defaultValue={60} />
      <div className="flex items-center justify-between">
        <ToggleGroup aria-label="View" defaultValue={["list"]} size="sm">
          <ToggleGroupItem value="list">List</ToggleGroupItem>
          <ToggleGroupItem value="grid">Grid</ToggleGroupItem>
        </ToggleGroup>
        <Button disabled>Save changes</Button>
      </div>
    </div>
  ),
};

/** The provider can suppress motion even when the host and OS allow it. */
export const ReducedMotionFeedback: Story = {
  ...FormFeedback,
  tags: ["play-fn"],
  decorators: [
    Story => (
      <UIProvider reducedMotion="always">
        <Story />
      </UIProvider>
    ),
  ],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const checkbox = canvas.getByRole("checkbox", { name: "My projects" });
    const radio = canvas.getByRole("radio", { name: "Mentions" });
    await userEvent.click(checkbox);
    await expect(checkbox).not.toBeChecked();
    await userEvent.click(checkbox);
    await userEvent.click(radio);
    for (const choice of [checkbox, radio]) {
      await expect(choice).toBeChecked();
      await expect(getComputedStyle(choice).transitionProperty).toBe("none");
      const indicator = choice.querySelector<HTMLElement>('[data-slot$="-indicator"]');
      await expect(indicator).toBeVisible();
      await expect(getComputedStyle(indicator!).transitionProperty).toBe("none");
      await expect(getComputedStyle(indicator!).scale).toBe("none");
    }
  },
};
