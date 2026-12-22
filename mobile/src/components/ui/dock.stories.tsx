import type { Meta, StoryObj } from "@storybook/react-native";
import FilePen from "lucide-react-native/icons/file-pen";
import Terminal from "lucide-react-native/icons/terminal";

import { AgentFace } from "./agent-face";
import { Button } from "./button";
import { DiffStat } from "./diff-stat";
import { Dock } from "./dock";
import { Text } from "./text";

const meta = {
  title: "Primitives/Dock",
  component: Dock,
  args: { children: null },
} satisfies Meta<typeof Dock>;

export default meta;
type Story = StoryObj<typeof meta>;

export const RunCommand: Story = {
  render: () => (
    <Dock>
      <Dock.Head title="Run a command" icon={Terminal} count="1 of 3" />
      <Dock.Code>make migrate ENV=staging VERSION=00142</Dock.Code>
      <Dock.Meta>~/dev/platform</Dock.Meta>
      <Dock.Actions>
        <Button label="Don't allow" variant="secondary" />
        <Button label="Allow once" />
      </Dock.Actions>
    </Dock>
  ),
};

/** A command that is longer than the phone wraps, so the user reads all of it. */
export const LongCommand: Story = {
  render: () => (
    <Dock>
      <Dock.Head title="Run a command" icon={Terminal} />
      <Dock.Code>
        {`psql "$REPLICA_URL" -c "select partner_id, count(*) from refunds where created_at > now() - interval '7 days' and status = 'partial' group by partner_id order by 2 desc limit 50"`}
      </Dock.Code>
      <Dock.Meta>
        ~/.compozy/worktrees/platform/fix-partial-refunds-for-every-partner-in-mexico
      </Dock.Meta>
      <Dock.Actions>
        <Button label="Don't allow" variant="secondary" />
        <Button label="Allow once" />
      </Dock.Actions>
    </Dock>
  ),
};

export const EditFile: Story = {
  render: () => (
    <Dock>
      <Dock.Head
        title="Edit a file"
        icon={FilePen}
        trailing={<DiffStat additions={42} deletions={7} />}
      />
      <Dock.Code>internal/refunds/partial.go</Dock.Code>
      <Dock.Actions>
        <Button label="Don't allow" variant="secondary" />
        <Button label="Allow once" />
      </Dock.Actions>
    </Dock>
  ),
};

/** The same card in the "Needs you" list: no shadow. */
export const InAList: Story = {
  render: () => (
    <Dock floating={false}>
      <Dock.Head
        title="Which partners go first?"
        leading={<AgentFace agent={{ name: "release-watch" }} size={34} state="needs-you" />}
      />
      <Dock.Body>
        <Text>Four partners still use the old webhook. I can move two of them today.</Text>
      </Dock.Body>
      <Dock.Actions>
        <Button label="Answer" />
      </Dock.Actions>
    </Dock>
  ),
};
