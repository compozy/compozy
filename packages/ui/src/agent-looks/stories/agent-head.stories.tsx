import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import spriteUrl from "lucide-static/sprite.svg?url";

import {
  AgentHead,
  characterName,
  CHARACTERS,
  familyName,
  type AgentLook,
  type AvatarFamily,
  type HeadMood,
} from "../index";

const FAMILIES = Object.keys(CHARACTERS) as AvatarFamily[];
const MOODS: readonly HeadMood[] = ["awake", "working", "asks", "problem", "asleep"];
const SIZES = [16, 20, 24, 32, 48, 64, 112];
const BOLT: AgentLook = { avatar: "character", character: "robots/bolt" };

/** One character of each family, and the looks that are not characters. */
const LOOKS: readonly AgentLook[] = [
  BOLT,
  { avatar: "character", character: "monsters/fuzz" },
  { avatar: "character", character: "animals/owl" },
  { avatar: "character", character: "people/headphones" },
  { avatar: "character", character: "gadgets/telly" },
  { avatar: "generated", seed: "triage", generation: 1 },
  { avatar: "icon", icon: "compass", color: "#2aa8a8" },
  { avatar: "emoji", emoji: "🌵", color: "#4cb782" },
];
const keyOf = (look: AgentLook) => (look.avatar === "character" ? look.character : look.avatar);

const meta: Meta<typeof AgentHead> = {
  title: "components/custom/AgentHead",
  component: AgentHead,
  args: { look: BOLT, size: 64, spriteUrl },
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "The head of an agent: a library character, a generated face, an icon or an emoji. The mood changes the face. Below 24 px a character uses its small drawing.",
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
      {FAMILIES.map(family => (
        <section className="flex flex-col gap-3" key={family}>
          <h2 className="text-heading font-medium text-fg-strong">{familyName(family, locale)}</h2>
          <div className="grid grid-cols-8 gap-4">
            {CHARACTERS[family].map(({ id }) => (
              <figure className="flex flex-col items-center gap-2" key={id}>
                <AgentHead look={{ avatar: "character", character: id }} size={64} />
                <figcaption className="text-center text-small-body text-fg">
                  {characterName(id, locale)}
                </figcaption>
              </figure>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

/** Each character in its own color, with its name in the language of the page. */
export const Library: Story = {
  parameters: { layout: "fullscreen" },
  render: () => <LibrarySheet />,
};

export const Moods: Story = {
  render: args => (
    <div className="flex flex-col gap-4">
      {LOOKS.map(look => (
        <div className="flex items-center gap-6" key={keyOf(look)}>
          {MOODS.map(mood => (
            <AgentHead {...args} key={mood} look={look} mood={mood} />
          ))}
        </div>
      ))}
    </div>
  ),
};

export const Sizes: Story = {
  render: args => (
    <div className="flex flex-col gap-4">
      {LOOKS.map(look => (
        <div className="flex items-center gap-4" key={keyOf(look)}>
          {SIZES.map(size => (
            <AgentHead {...args} key={size} look={look} size={size} />
          ))}
        </div>
      ))}
    </div>
  ),
};
