import type { Meta, StoryObj } from "@storybook/react-vite";

import { FileTypeIcon } from "../file-type-icon";

const NAMES = [
  "main.go",
  "app.tsx",
  "index.ts",
  "server.js",
  "README.md",
  "package.json",
  "styles.css",
  "page.html",
  "deploy.yml",
  "query.sql",
  "people.csv",
  "logo.png",
  "Dockerfile",
  "notes.txt",
  "archive.bin",
];

const meta: Meta<typeof FileTypeIcon> = {
  title: "components/files/FileTypeIcon",
  component: FileTypeIcon,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "The icon that `FileTree` gives a file, for a list, a tab or a card that names a file outside the tree. It is decorative, so keep the file name beside it. A type that the set does not know gets the grey page.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Types: Story = {
  args: { path: "main.go" },
  render: () => (
    <ul className="grid w-80 grid-cols-2 gap-2 text-small-body text-fg">
      {NAMES.map(name => (
        <li key={name} className="flex items-center gap-2">
          <FileTypeIcon path={name} />
          {name}
        </li>
      ))}
    </ul>
  ),
};

export const TypesLight: Story = { ...Types, globals: { theme: "light" } };
