import type { Meta, StoryObj } from "@storybook/react-native";
import { View } from "react-native";
import { ScopedTheme } from "uniwind";

import { CodeBlock } from "./code-block";

const meta = {
  title: "Primitives/Code block",
  component: CodeBlock,
  args: { code: "go test ./internal/session/..." },
} satisfies Meta<typeof CodeBlock>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Command: Story = {};

export const WithLanguage: Story = {
  args: {
    language: "ts",
    code: [
      "export function needsYouBadge(count: number) {",
      "  if (count <= 0) return undefined;",
      '  return count > 99 ? "99+" : String(count);',
      "}",
    ].join("\n"),
  },
};

export const LongLine: Story = {
  args: {
    language: "sh",
    code: "git log --oneline --decorate --graph --since='2 weeks ago' -- internal/remotehost internal/cloud/control",
  },
};

const SAMPLES = [
  {
    language: "tsx",
    code: `import { View } from "react-native";

/** One session in the list. */
export function SessionRow({ session, onPress }: SessionRowProps) {
  const [open, setOpen] = useState(false);
  if (session.turns === 0) return null;
  return (
    <Row title={session.title} onPress={() => setOpen(!open)}>
      {open ? <Text tone="muted">Last turn</Text> : null}
    </Row>
  );
}`,
  },
  {
    language: "go",
    code: `// Read loads one session.
func (s *Store) Read(ctx context.Context, id string) (*Session, error) {
	row := s.db.QueryRowContext(ctx, "SELECT id FROM sessions WHERE id = ?", id)
	var session Session
	if err := row.Scan(&session.ID); err != nil {
		return nil, fmt.Errorf("read session %q: %w", id, err)
	}
	return &session, nil
}`,
  },
  {
    language: "diff",
    code: `@@ -12,3 +12,3 @@
 export const SETTLE_MS = 300;
-const limit = 30;
+const limit = 60;`,
  },
];

/** The same code in the light and the dark scheme, whatever the gallery theme is. */
export const SyntaxColors: Story = {
  render: () => (
    <View className="gap-4">
      {(["light", "dark"] as const).map(theme => (
        <ScopedTheme key={theme} theme={theme}>
          <View className="gap-3 rounded-field bg-background p-3">
            {SAMPLES.map(sample => (
              <CodeBlock key={sample.language} {...sample} />
            ))}
          </View>
        </ScopedTheme>
      ))}
    </View>
  ),
};
