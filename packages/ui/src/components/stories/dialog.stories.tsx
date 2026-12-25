import type { Meta, StoryObj } from "@storybook/react-vite";
import { useRef, useState } from "react";
import { expect, userEvent, waitFor, within } from "storybook/test";

import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "../dialog";
import { Button } from "../button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "../dropdown-menu";
import { Input } from "../input";
import { Label } from "../label";

const meta: Meta<typeof Dialog> = {
  title: "components/ui/Dialog",
  component: Dialog,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Modal dialog built on Base UI. Its portal mounts and unmounts directly without a separate exit-animation lifecycle.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

function NestedFocusDialog() {
  const [open, setOpen] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const cancelRef = useRef<HTMLButtonElement | null>(null);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <Button onClick={() => setOpen(true)}>Open projects</Button>
      <DialogContent>
        <DialogTitle>Projects</DialogTitle>
        <DialogDescription>Manage your project.</DialogDescription>
        <Button onClick={() => setConfirming(true)}>Archive project</Button>
        <Dialog open={confirming} onOpenChange={setConfirming}>
          <DialogContent initialFocus={cancelRef}>
            <DialogTitle>Archive project?</DialogTitle>
            <DialogDescription>Hide this project from navigation.</DialogDescription>
            <DialogClose ref={cancelRef} render={<Button>Cancel</Button>} />
          </DialogContent>
        </Dialog>
      </DialogContent>
    </Dialog>
  );
}

/** A nested modal takes focus before its parent becomes hidden to assistive technology. */
export const NestedFocusHandoff: Story = {
  tags: ["play-fn"],
  render: () => <NestedFocusDialog />,
  play: async ({ canvasElement }) => {
    await userEvent.click(within(canvasElement).getByRole("button", { name: "Open projects" }));
    const page = within(document.body);
    await userEvent.click(await page.findByRole("button", { name: "Archive project" }));
    await waitFor(() => expect(page.getByRole("button", { name: "Cancel" })).toHaveFocus());
    await userEvent.keyboard("{Escape}");
    await waitFor(() =>
      expect(page.getByRole("button", { name: "Archive project" })).toHaveFocus()
    );
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(page.getByRole("button", { name: "Open projects" })).toHaveFocus());
  },
};

function MenuOpenedDialog() {
  const [open, setOpen] = useState(false);
  return (
    <div className="flex gap-2">
      <Button variant="outline">New task</Button>
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant="outline">Task actions</Button>} />
        <DropdownMenuContent>
          <DropdownMenuItem onClick={() => setOpen(true)}>Rename</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogTitle>Rename task</DialogTitle>
          <DialogDescription>Update the display name of the task.</DialogDescription>
          <Input aria-label="Task name" defaultValue="Spin up agent" />
        </DialogContent>
      </Dialog>
    </div>
  );
}

/** The menu closes with the item that opened the dialog, so focus returns to the menu trigger. */
export const OpenedFromMenu: Story = {
  tags: ["play-fn"],
  render: () => <MenuOpenedDialog />,
  play: async ({ canvasElement }) => {
    const trigger = within(canvasElement).getByRole("button", { name: "Task actions" });
    const page = within(document.body);
    await userEvent.click(trigger);
    await userEvent.click(await page.findByRole("menuitem", { name: "Rename" }));
    await userEvent.click(await page.findByRole("textbox", { name: "Task name" }));
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(page.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(trigger).toHaveFocus());
  },
};

function BasicDialog() {
  return (
    <Dialog>
      <DialogTrigger render={<Button>Rename task</Button>} />
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Rename task</DialogTitle>
          <DialogDescription>
            Update the display name of the currently selected task.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-2 px-0 py-2">
          <Label htmlFor="task-name">Name</Label>
          <Input id="task-name" defaultValue="Spin up agent" />
        </div>
        <DialogFooter>
          <DialogClose render={<Button variant="ghost">Cancel</Button>} />
          <DialogClose render={<Button>Save</Button>} />
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Standard dialog composition with title, description, form field, and actions. */
export const Default: Story = {
  args: {},
  render: () => <BasicDialog />,
};

/** At short viewport heights the bottom actions remain reachable by scrolling or Tab. */
export const ShortViewport: Story = {
  render: () => (
    <Dialog defaultOpen>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Review changes to workspace defaults</DialogTitle>
          <DialogDescription>
            These defaults apply to new sessions in this workspace.
          </DialogDescription>
        </DialogHeader>
        {["Default agent", "Profile", "Working directory"].map(label => (
          <label className="grid gap-1" key={label}>
            {label}
            <Input />
          </label>
        ))}
        <DialogFooter>
          <DialogClose render={<Button variant="outline">Cancel</Button>} />
          <Button>Save defaults</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  ),
};

/** Interaction contract for focus and immediate portal unmount on Escape. */
export const OpenAndFocus: Story = {
  args: {},
  render: () => <BasicDialog />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const trigger = await canvas.findByRole("button", { name: "Rename task" });
    await userEvent.click(trigger);
    const dialog = await waitFor(() => within(document.body).getByRole("dialog"));
    await expect(dialog).toBeInTheDocument();
    const input = await within(document.body).findByLabelText("Name");
    await expect(input).toHaveValue("Spin up agent");
    await userEvent.keyboard("{Escape}");
    await waitFor(
      () => expect(within(document.body).queryByRole("dialog")).not.toBeInTheDocument(),
      { timeout: 2000 }
    );
  },
};

/** Dialog whose visible close affordance is supplied by its action row. */
export const HiddenCloseButton: Story = {
  args: {},
  render: () => (
    <Dialog>
      <DialogTrigger render={<Button variant="outline">Open</Button>} />
      <DialogContent showCloseButton={false}>
        <DialogTitle>Confirm</DialogTitle>
        <DialogDescription>The close button is hidden.</DialogDescription>
        <DialogFooter>
          <DialogClose render={<Button>Got it</Button>} />
        </DialogFooter>
      </DialogContent>
    </Dialog>
  ),
};

/** Ruled-header variant for dialogs whose body owns its padding. */
export const RuledHeader: Story = {
  args: {},
  parameters: {
    docs: {
      description: {
        story:
          '`DialogHeader variant="ruled"` adds the panel-tone background and `border-b border-line` rule with the canonical `px-5 py-4` rhythm. Pair with `DialogContent unframed` so the dialog body owns its own padding.',
      },
    },
  },
  render: () => (
    <Dialog defaultOpen>
      <DialogContent unframed className="sm:max-w-md" data-testid="ruled-header-dialog">
        <DialogHeader variant="ruled">
          <DialogTitle>Add workspace</DialogTitle>
          <DialogDescription>
            Pick the global home directory or register a manual workspace path.
          </DialogDescription>
        </DialogHeader>
        <div className="p-5 text-sm text-muted-foreground">Body content lives below the rule.</div>
      </DialogContent>
    </Dialog>
  ),
};

export const RuledFooter: Story = {
  args: {},
  parameters: {
    docs: {
      description: {
        story:
          '`DialogFooter variant="ruled"` matches the header with a `border-t` hairline, `px-5 py-3`, and the same `--color-canvas` fill so the unframed shell is one surface.',
      },
    },
  },
  render: () => (
    <Dialog defaultOpen>
      <DialogContent unframed className="sm:max-w-md" data-testid="ruled-footer-dialog">
        <div className="p-5">
          <DialogTitle className="text-base font-medium">Discard draft?</DialogTitle>
          <DialogDescription className="mt-2">
            This task draft has not been saved. Discarding will remove it from the inbox.
          </DialogDescription>
        </div>
        <DialogFooter variant="ruled">
          <DialogClose render={<Button variant="ghost">Cancel</Button>} />
          <DialogClose render={<Button>Discard</Button>} />
        </DialogFooter>
      </DialogContent>
    </Dialog>
  ),
};

export const Unframed: Story = {
  args: {},
  parameters: {
    docs: {
      description: {
        story:
          "`DialogContent unframed` removes the default `gap-4 p-4` chrome. Useful when the consumer composes its own header, body, and footer padding (typically alongside the ruled header/footer variants).",
      },
    },
  },
  render: () => (
    <Dialog defaultOpen>
      <DialogContent unframed className="sm:max-w-md" data-testid="unframed-dialog">
        <div
          data-testid="unframed-body"
          className="flex flex-col gap-3 p-5 text-sm text-muted-foreground"
        >
          <DialogTitle className="text-base font-medium text-fg">Composed body</DialogTitle>
          <p>The host owns gutters and rhythm -- the dialog ships only the canvas + border.</p>
        </div>
      </DialogContent>
    </Dialog>
  ),
};

export const RuledFull: Story = {
  args: {},
  parameters: {
    docs: {
      description: {
        story:
          "Ruled header + ruled footer + unframed body -- the canonical Compozy dialog chrome.",
      },
    },
  },
  render: () => (
    <Dialog defaultOpen>
      <DialogContent unframed className="sm:max-w-md" data-testid="ruled-full-dialog">
        <DialogHeader variant="ruled">
          <DialogTitle>Connect workspace</DialogTitle>
          <DialogDescription>
            Confirm the workspace path before Compozy starts the daemon.
          </DialogDescription>
        </DialogHeader>
        <div className="p-5">
          <Label htmlFor="ruled-full-name">Workspace path</Label>
          <Input id="ruled-full-name" defaultValue="/Users/pedro/Dev/compozy" />
        </div>
        <DialogFooter variant="ruled">
          <DialogClose render={<Button variant="ghost">Cancel</Button>} />
          <DialogClose render={<Button>Connect</Button>} />
        </DialogFooter>
      </DialogContent>
    </Dialog>
  ),
};

export const LongTitle: Story = {
  render: () => (
    <Dialog defaultOpen>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Archive workspace web-platform-integration-preview?</DialogTitle>
          <DialogDescription>You can reopen this workspace from the archive.</DialogDescription>
        </DialogHeader>
      </DialogContent>
    </Dialog>
  ),
};
