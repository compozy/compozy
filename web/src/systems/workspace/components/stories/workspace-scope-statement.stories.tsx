import type { Meta, StoryObj } from "@storybook/react-vite";

import { CenteredSurface } from "@/storybook/story-layout";

import { WorkspaceScopeStatement } from "../workspace-scope-statement";

const meta: Meta<typeof WorkspaceScopeStatement> = {
  title: "systems/workspace/components/WorkspaceScopeStatement",
  component: WorkspaceScopeStatement,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Read-only landing statement for create, install, session, and edit surfaces. Scope changes happen at the menubar — this never opens a picker.",
      },
    },
  },
  decorators: [
    Story => (
      <CenteredSurface className="p-6">
        <Story />
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Compact chip variant; entity editors use the footer note instead. */
export const CreateWorkspaceChip: Story = {
  args: {
    destination: "alpha",
    kind: "create",
    variant: "chip",
  },
};

/** Note used in dialog footers for work outside any project. */
export const CreateUserNote: Story = {
  args: {
    destination: "User",
    kind: "create",
    scope: "user",
    variant: "note",
  },
};

/** Install landing for a user-layer MCP or extension. */
export const InstallUserNote: Story = {
  args: {
    destination: "User",
    kind: "install",
    scope: "user",
    variant: "note",
  },
};

/** Session create names the folder the session will run in. */
export const SessionWorkspaceNote: Story = {
  args: {
    destination: "alpha",
    kind: "session",
    root: "/workspace/alpha",
    variant: "note",
  },
};

/** Edit mode states the existing record's destination. */
export const EditChip: Story = {
  args: {
    destination: "alpha",
    kind: "edit",
    variant: "chip",
  },
};

export const LongDestination: Story = {
  args: {
    variant: "chip",
    kind: "create",
    scope: "project",
    destination: "customer-experience-internationalization-production",
  },
  render: args => (
    <div className="w-60 max-w-full">
      <WorkspaceScopeStatement {...args} />
    </div>
  ),
};
