import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import type { AddProjectState } from "../../lib/computer-projects";
import { placementCandidateViews, placementExclusionViews } from "../../lib/placement-candidates";
import { RunOnNotices } from "../run-on-notices";

const meta = {
  title: "systems/computers/components/RunOnNotices",
  component: RunOnNotices,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="w-full max-w-lg p-6">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
} satisfies Meta<typeof RunOnNotices>;

export default meta;
type Story = StoryObj<typeof meta>;

export const AutoUsesThisComputer: Story = {
  args: {
    autoReason: "This computer has room (4 of 12 agents).",
    autoCandidates: placementCandidateViews(
      {
        candidates: [
          candidate("local", "office-mac", "selected", 4, 12),
          candidate("cmp_devbox", "devbox", "available", 3, 8),
        ],
      },
      "en"
    ),
  },
};

export const AutoUsesAnotherComputer: Story = {
  args: {
    autoReason: "This computer is at its automatic limit (12 of 12 agents).",
    autoCandidates: placementCandidateViews(
      {
        candidates: [
          candidate("cmp_devbox", "devbox", "selected", 3, 8),
          candidate("local", "office-mac", "automatic_limit_reached", 12, 12),
          candidate("cmp_laptop", "laptop", "on_battery", 0, 6),
          { ...candidate("cmp_gpu", "gpu-vm", "no_answer", 0, 0), agents: null },
          { ...candidate("cmp_nas", "build-box", "manual_only", 0, 0), agents: null },
        ],
      },
      "en"
    ),
  },
};

export const AutoAllFull: Story = {
  args: {
    autoReason: "All computers are at their automatic limit.",
    autoCandidates: placementCandidateViews(
      {
        candidates: [
          candidate("local", "office-mac", "selected", 12, 12),
          candidate("cmp_devbox", "devbox", "automatic_limit_reached", 8, 8),
        ],
      },
      "en"
    ),
  },
};

export const AutoNoEligibleComputer: Story = {
  args: {
    autoNoEligible: true,
    autoCandidates: placementExclusionViews(
      { local: "local_execution_disabled", cmp_devbox: "project_not_found" },
      [{ id: "cmp_devbox", name: "devbox" }],
      "en"
    ),
  },
};

export const AutoCanAddProject: Story = { args: withoutProject({ status: "idle" }) };

export const AutoAddsProject: Story = { args: withoutProject({ status: "adding" }) };

export const AutoCouldNotAddProject: Story = {
  args: withoutProject({
    status: "failed",
    message:
      "devbox could not clone storefront: git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
  }),
};

function withoutProject(addProject: AddProjectState) {
  return {
    autoReason: "This computer has room (4 of 12 agents).",
    autoCandidates: placementCandidateViews(
      {
        candidates: [
          candidate("local", "office-mac", "selected", 4, 12),
          { ...candidate("cmp_devbox", "devbox", "project_not_found", 0, 0), agents: null },
          candidate("cmp_laptop", "laptop", "on_battery", 0, 6),
        ],
      },
      "en"
    ).map(view => (view.id === "cmp_devbox" ? { ...view, addProject } : view)),
    onAddProject: fn(),
  };
}

function candidate(id: string, name: string, state: string, occupied: number, limit: number) {
  return { computer_id: id, name, preference: 50, agents: { occupied, limit }, state };
}
