import type { Meta, StoryObj } from "@storybook/react-vite";
import { Surface } from "@compozy/ui";
import { fn } from "storybook/test";

import { pdfFixture } from "../../mocks/browser-pdf";
import { downloadFixtures, downloadStates } from "../../mocks/browser-window-fixtures";
import { BrowserDownloads } from "../browser-downloads";
import { BrowserClipboardNotice } from "../browser-infobar";
import { BrowserPdfView } from "../browser-pdf-view";

const meta: Meta<typeof BrowserDownloads> = {
  title: "systems/browser/components/BrowserDownloads",
  component: BrowserDownloads,
  args: {
    items: downloadFixtures,
    defaultOpen: true,
    onSave: fn(),
    onCancel: fn(),
    onRetry: fn(),
    onShow: fn(),
    onClear: fn(),
  },
  parameters: {
    docs: {
      description: {
        component:
          "The files of a page. A file that you requested saves itself. A file of an agent waits for Save.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const InProgress: Story = { args: { items: downloadStates.progress } };

export const Failed: Story = { args: { items: downloadStates.failed } };

export const WaitForSave: Story = { args: { items: downloadStates.agent } };

export const Empty: Story = { args: { items: [] } };

/** The manual step when the operator's browser refuses the clipboard. */
export const ClipboardRefused: Story = {
  parameters: { layout: "fullscreen" },
  render: () => <BrowserClipboardNotice onCopy={fn()} onDismiss={fn()} />,
};

/** A PDF opens in the page area. */
export const Pdf: Story = {
  parameters: { layout: "fullscreen" },
  render: () => (
    <Surface size="flush" className="h-dvh w-full overflow-hidden">
      <BrowserPdfView
        name={pdfFixture.name}
        file={pdfFixture.file}
        onDownload={fn()}
        onClose={fn()}
      />
    </Surface>
  ),
};
