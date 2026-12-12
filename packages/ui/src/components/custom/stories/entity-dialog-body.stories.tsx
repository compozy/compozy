import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";

import { Layers } from "../../../icons";
import { Dialog, DialogContent } from "../../dialog";
import { dialogShellClass } from "../../../lib/dialog-shell";
import { EntityDialogBody } from "../entity-dialog-body";
import { EntityDialogFooter } from "../entity-dialog-footer";
import { EntityDialogHeader } from "../entity-dialog-header";
import { FormSection } from "../form-section";

const meta: Meta<typeof EntityDialogBody> = {
  title: "components/custom/EntityDialogBody",
  component: EntityDialogBody,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          'Modal body region and sole scroll owner. `variant="split"` hosts a body carrying a large expanding component: a 1fr main pane and a 420px side pane on canvas, each scrolling independently, stacking in a narrow dialog or viewport.',
      },
    },
  },
};

export default meta;
// Storybook intersects discriminated-union component props when deriving args,
// which collapses EntityDialogBodyProps to `never`. These stories compose the
// union branches explicitly, so their controls contract is the shared div base.
type Story = StoryObj<ComponentProps<"div">>;

function Placeholder({ label }: { label: string }) {
  return (
    <div className="rounded-md bg-canvas px-3 py-6 text-center text-form-hint text-subtle">
      {label}
    </div>
  );
}

export const Default: Story = {
  args: {},
  render: () => (
    <Dialog defaultOpen>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("md")}`}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader eyebrow="Workspace" icon={Layers} title="Add workspace" />
        <EntityDialogBody>
          <FormSection title="Location">
            <Placeholder label="Directory browser" />
          </FormSection>
        </EntityDialogBody>
        <EntityDialogFooter onCancel={() => {}} primaryLabel="Add workspace" />
      </DialogContent>
    </Dialog>
  ),
};

export const NarrowSplit: Story = {
  args: {},
  render: () => (
    <Dialog defaultOpen>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("sm")}`}
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader icon={Layers} title="Add workspace" />
        <EntityDialogBody variant="split" side={<Placeholder label="Session defaults" />}>
          <Placeholder label="Directory browser" />
        </EntityDialogBody>
        <EntityDialogFooter onCancel={() => {}} primaryLabel="Add workspace" />
      </DialogContent>
    </Dialog>
  ),
};

export const Split: Story = {
  args: {},
  parameters: {
    docs: {
      description: { story: "The `xl` host pairs with the split body for workspace-scale tasks." },
    },
  },
  render: () => (
    <Dialog defaultOpen>
      <DialogContent
        className={`grid-rows-[auto_minmax(0,1fr)_auto] ${dialogShellClass("xl", { fill: true })}`}
        data-testid="entity-dialog-body-split"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description="Register a folder as a workspace and set the defaults every session inherits."
          eyebrow="Workspace"
          icon={Layers}
          title="Add workspace"
        />
        <EntityDialogBody
          side={
            <FormSection title="Session defaults">
              <Placeholder label="Default agent" />
              <Placeholder label="Agent profile" />
            </FormSection>
          }
          variant="split"
        >
          <FormSection title="Location">
            <Placeholder label="Directory browser" />
          </FormSection>
        </EntityDialogBody>
        <EntityDialogFooter
          hint="The root folder cannot change after the workspace is registered."
          onCancel={() => {}}
          primaryLabel="Add workspace"
        />
      </DialogContent>
    </Dialog>
  ),
};
