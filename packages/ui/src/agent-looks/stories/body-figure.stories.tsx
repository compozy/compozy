import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import spriteUrl from "lucide-static/sprite.svg?url";

import type { AgentLook } from "../index";
import {
  BODIES,
  BodyFigure,
  bodyGroupName,
  bodyName,
  bodyOf,
  type AgentLight,
  type BodyGroup,
  type BodyPose,
} from "../bodies/index";

const GROUPS: readonly BodyGroup[] = ["outfits", "rides", "odd"];
const POSES: readonly BodyPose[] = ["wait", "work", "ask", "done", "failed", "sleep"];
const LIGHTS: readonly AgentLight[] = ["on", "pulse", "off"];
const CAT: AgentLook = { avatar: "character", character: "animals/cat" };

/** Each kind of head. */
const HEADS: readonly AgentLook[] = [
  CAT,
  { avatar: "generated", seed: "triage", generation: 1 },
  { avatar: "icon", icon: "compass", color: "#2aa8a8" },
  { avatar: "emoji", emoji: "🚀", color: "#4ea7fc" },
];

const meta: Meta<typeof BodyFigure> = {
  title: "components/custom/BodyFigure",
  component: BodyFigure,
  args: { body: bodyOf("outfits/hoodie"), look: CAT, pose: "wait", size: 156, spriteUrl },
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "An always-on agent on the map: its head on its body, with the cyan light. Each body has six poses, and each head fits each body.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

function LibrarySheet() {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-6 p-6">
      {GROUPS.map(group => (
        <section className="flex flex-col gap-3" key={group}>
          <h2 className="text-heading font-medium text-fg-strong">
            {bodyGroupName(group, locale)}
          </h2>
          <div className="grid grid-cols-6 gap-4">
            {BODIES.filter(({ id }) => id.startsWith(`${group}/`)).map(body => (
              <figure className="flex flex-col items-center gap-2" key={body.id}>
                <BodyFigure body={body} look={CAT} pose="wait" size={132} still />
                <figcaption className="text-center text-small-body text-fg">
                  {bodyName(body.id, locale)}
                </figcaption>
              </figure>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

/** Each body in its own color, with its name in the language of the page. */
export const Library: Story = {
  parameters: { layout: "fullscreen" },
  render: () => <LibrarySheet />,
};

/** Each body in its six poses. */
export const Poses: Story = {
  parameters: { layout: "fullscreen" },
  render: args => (
    <div className="flex flex-col gap-4 p-6">
      {BODIES.map(body => (
        <div className="flex items-center gap-4" key={body.id}>
          {POSES.map(pose => (
            <BodyFigure {...args} body={body} key={pose} pose={pose} size={132} still />
          ))}
        </div>
      ))}
    </div>
  ),
};

/** Each kind of head, with the crown of a leader. */
export const Heads: Story = {
  render: args => (
    <div className="flex items-center gap-4">
      {HEADS.map(look => (
        <BodyFigure {...args} crown key={look.avatar} look={look} />
      ))}
    </div>
  ),
};

/** On, with a heartbeat, and off for a paused agent. */
export const Lights: Story = {
  render: args => (
    <div className="flex items-center gap-4">
      {LIGHTS.map(light => (
        <BodyFigure {...args} key={light} light={light} />
      ))}
    </div>
  ),
};
