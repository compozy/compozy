import type { Meta, StoryObj } from "@storybook/react-native";

import { Markdown } from "./markdown";

const AGENT_REPLY = `The flaky test is fixed. The stream closed before the last event reached the reader.

## What changed

- \`stream.go\` waits for the reader before it closes.
- The test uses a signal, **not** a sleep.
- See the [Go memory model](https://go.dev/ref/mem) for the ordering rule.

\`\`\`go
func (s *Stream) Close() error {
	s.once.Do(func() { close(s.done) })
	return s.drain()
}
\`\`\`

> The old test passed only when the machine was idle.`;

const LISTS = `### Plan

1. Reproduce the failure
2. Find the race
3. Fix it and run the suite

### Tasks

- [x] Reproduce the failure
- [x] Find the race
- [ ] Run the suite
  - unit tests
  - integration tests`;

const TABLE = `| Package | Tests |
| --- | --- |
| session | 214 |
| remotehost | 96 |

The table is narrower than the screen, so its columns fill the width.

| Command | What it does | Exit code | Time |
| :-- | --- | :-: | --: |
| \`make gate\` | Runs lint, types, and the tests of the **changed** packages | 0 | 48 s |
| \`make gate-full\` | Runs every check that CI runs, then writes the [report](https://compozy.com) | 1 | 6 min |

A wide table scrolls sideways.`;

const meta = {
  title: "Primitives/Markdown",
  component: Markdown,
  args: { children: AGENT_REPLY },
} satisfies Meta<typeof Markdown>;

export default meta;
type Story = StoryObj<typeof meta>;

export const AgentReply: Story = {};

export const Lists: Story = { args: { children: LISTS } };

export const Table: Story = { args: { children: TABLE } };

/** The parser cannot read a table without its separator row, so the source stays. */
export const UnreadableTable: Story = {
  args: { children: "| Package | Tests |\n| session | 214 |" },
};
