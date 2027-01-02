import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import type { AddProjectState, ComputerProjectView } from "../../lib/computer-projects";
import { ComputerProjectsView } from "../computer-projects";

const PATH = "/home/dev/Code";

const meta = {
  title: "systems/computers/components/ComputerProjects",
  component: ComputerProjectsView,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="w-full max-w-md p-6">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
  args: {
    available: true,
    computerName: "devbox",
    error: null,
    isLoading: false,
    manualOnly: false,
    onAdd: fn(),
    onRetryRead: fn(),
    projects: [],
  },
} satisfies Meta<typeof ComputerProjectsView>;

export default meta;
type Story = StoryObj<typeof meta>;

export const AllPresent: Story = {};

export const Missing: Story = {
  args: {
    projects: [
      project("storefront"),
      project("billing-api"),
      { ...project("scratch"), hasOrigin: false },
    ],
  },
};

export const Adding: Story = {
  args: { projects: [project("storefront", { status: "adding" }), project("billing-api")] },
};

export const AddedAndReady: Story = {
  args: {
    projects: [
      project("storefront", {
        status: "added",
        project: { path: `${PATH}/storefront`, created: true, missing: [] },
      }),
      project("billing-api"),
    ],
  },
};

export const AddedWithMissingItems: Story = {
  args: {
    manualOnly: true,
    projects: [
      project("storefront", {
        status: "added",
        project: {
          path: `${PATH}/storefront`,
          created: true,
          missing: [{ state: "provider_unavailable", name: "claude" }],
        },
      }),
      project("billing-api"),
    ],
  },
};

export const Failed: Story = {
  args: {
    projects: [
      project("storefront", {
        status: "failed",
        message:
          "devbox could not clone storefront: git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
      }),
      project("billing-api"),
    ],
  },
};

export const OlderComputer: Story = {
  args: {
    projects: [
      project("storefront", {
        status: "added",
        project: { path: `${PATH}/storefront`, created: null, missing: null },
      }),
    ],
  },
};

function project(name: string, state: AddProjectState = { status: "idle" }): ComputerProjectView {
  return { id: `ws_${name}`, name, hasOrigin: true, state };
}
