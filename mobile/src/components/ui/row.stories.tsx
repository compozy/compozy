import type { Meta, StoryObj } from "@storybook/react-native";
import Monitor from "lucide-react-native/icons/monitor";

import { Badge } from "./badge";
import { Icon } from "./icon";
import { Row } from "./row";
import { Surface } from "./surface";
import { Text } from "./text";

const noop = () => undefined;

const meta = {
  title: "Primitives/Row",
  component: Row,
  args: { title: "Studio MacBook Pro" },
  decorators: [
    Story => (
      <Surface padded={false}>
        <Story />
      </Surface>
    ),
  ],
} satisfies Meta<typeof Row>;

export default meta;
type Story = StoryObj<typeof meta>;

export const TitleOnly: Story = { args: { divider: false } };

export const OpensAScreen: Story = {
  args: {
    subtitle: "macOS",
    leading: <Icon icon={Monitor} />,
    chevron: true,
    divider: false,
    onPress: noop,
  },
};

export const WithBadge: Story = {
  args: { trailing: <Badge label="Online" tone="success" />, divider: false },
};

export const Group: Story = {
  render: () => (
    <>
      <Row title="Terms" chevron onPress={noop} />
      <Row title="Privacy Policy" chevron onPress={noop} />
      <Row
        title="Version"
        divider={false}
        trailing={
          <Text variant="callout" tone="muted">
            0.1.0
          </Text>
        }
      />
    </>
  ),
};

export const LongText: Story = {
  args: {
    title: "Fix the flaky integration test in the session event stream",
    subtitle: "compozy · Studio MacBook Pro · 4 min ago",
    chevron: true,
    divider: false,
    onPress: noop,
  },
};
