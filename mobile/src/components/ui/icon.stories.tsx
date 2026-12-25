import type { Meta, StoryObj } from "@storybook/react-native";
import Hand from "lucide-react-native/icons/hand";
import LockKeyhole from "lucide-react-native/icons/lock-keyhole";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import Monitor from "lucide-react-native/icons/monitor";
import Settings from "lucide-react-native/icons/settings";
import { View } from "react-native";

import { Icon } from "./icon";

const meta = {
  title: "Primitives/Icon",
  component: Icon,
  args: { icon: Monitor },
} satisfies Meta<typeof Icon>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Glyphs: Story = {
  render: () => (
    <View className="flex-row gap-5">
      <Icon icon={MessagesSquare} size={24} />
      <Icon icon={Hand} size={24} />
      <Icon icon={Monitor} size={24} />
      <Icon icon={Settings} size={24} />
      <Icon icon={LockKeyhole} size={24} />
    </View>
  ),
};

export const Colors: Story = {
  render: () => (
    <View className="flex-row gap-5">
      <Icon icon={Monitor} size={24} color="foreground" />
      <Icon icon={Monitor} size={24} color="muted-foreground" />
      <Icon icon={Monitor} size={24} color="brand-strong" />
      <Icon icon={Monitor} size={24} color="warning" />
      <Icon icon={Monitor} size={24} color="destructive" />
    </View>
  ),
};
