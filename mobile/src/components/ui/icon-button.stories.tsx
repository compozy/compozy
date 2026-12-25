import type { Meta, StoryObj } from "@storybook/react-native";
import Ellipsis from "lucide-react-native/icons/ellipsis";
import FileText from "lucide-react-native/icons/file-text";
import Laptop from "lucide-react-native/icons/laptop";
import Plus from "lucide-react-native/icons/plus";
import Terminal from "lucide-react-native/icons/terminal";
import { View } from "react-native";

import { IconButton } from "./icon-button";
import { IconWell } from "./icon-well";

const noop = () => undefined;

const meta = {
  title: "Primitives/Icon button",
  component: IconButton,
  args: { icon: Plus, label: "New session", onPress: noop },
} satisfies Meta<typeof IconButton>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Variants: Story = {
  render: () => (
    <View className="flex-row gap-2">
      <IconButton icon={Ellipsis} label="Session actions" onPress={noop} />
      <IconButton icon={Plus} label="New session" onPress={noop} variant="filled" />
      <IconButton icon={Plus} label="New session" onPress={noop} variant="filled" disabled />
    </View>
  ),
};

export const Wells: Story = {
  render: () => (
    <View className="flex-row items-center gap-3">
      <IconWell icon={Terminal} />
      <IconWell icon={FileText} />
      <IconWell icon={Laptop} tone="neutral" size={42} />
    </View>
  ),
};
