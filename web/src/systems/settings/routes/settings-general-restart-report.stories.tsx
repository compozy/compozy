import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, HttpResponse, type HttpHandler } from "msw";
import { userEvent, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";

import {
  earlierRestartsFixture,
  restartHandlers,
  restartReportFixture,
  restartReportManyItemsFixture,
  restartReportOpenItemsFixture,
  restartReportSettledItemsFixture,
  type RestartMockState,
} from "../mocks";
import type { RestartReportItem } from "../types";

/** Settings › General as a notice about the newest restart opens it. */
function opened(...handlers: HttpHandler[]) {
  return {
    ...appRouteParameters("/settings/general?restart=newest&notice=story"),
    ...storybookMswParameters({ settings: handlers }),
  };
}

function withReport(items: RestartReportItem[], state: Omit<RestartMockState, "reports"> = {}) {
  const reports = [restartReportFixture(items), ...earlierRestartsFixture];
  return opened(...restartHandlers({ ...state, reports }));
}

const needsYou = withReport([
  ...restartReportOpenItemsFixture,
  ...restartReportSettledItemsFixture,
]);

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsGeneralRestartReport",
  component: StorybookRouteCanvas,
  args: {},
  parameters: needsYou,
  render: () => <StorybookWorkspaceSetup />,
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Selects a button by its name, which is the same in the prototype. */
function select(name: RegExp): Story["play"] {
  return async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click(await page.findByRole("button", { name }, { timeout: 10_000 }));
  };
}

/** Prototype state `needs-you`. */
export const NeedsYou: Story = {};

/** Prototype state `continuing-all`. */
export const ContinuingAll: Story = {
  parameters: opened(
    compozyApiMock.post("/api/daemon/restarts/{id}/continue", async () => {
      await delay("infinite");
      return HttpResponse.json({ results: [] });
    }),
    ...restartHandlers({
      reports: [
        restartReportFixture([
          ...restartReportOpenItemsFixture,
          ...restartReportSettledItemsFixture,
        ]),
        ...earlierRestartsFixture,
      ],
    })
  ),
  play: select(/^Continue all/u),
};

/** Prototype state `partly`. */
export const Partly: Story = {
  parameters: withReport([...restartReportOpenItemsFixture, ...restartReportSettledItemsFixture], {
    refused: { int_orders: "provider_unavailable" },
  }),
  play: select(/^Continue all/u),
};

/** Prototype state `all-well`. */
export const AllWell: Story = { parameters: withReport(restartReportSettledItemsFixture) };

/** Prototype state `details`. */
export const Details: Story = {
  parameters: withReport(restartReportSettledItemsFixture),
  play: select(/^2 continued/u),
};

/** Prototype state `in-progress`. */
export const InProgress: Story = {
  parameters: withReport(
    restartReportSettledItemsFixture.map(item =>
      item.kind === "turn" ? { ...item, outcome: "pending" } : item
    )
  ),
};

/** Prototype state `earlier-only`. */
export const EarlierOnly: Story = {
  parameters: withReport([
    ...restartReportOpenItemsFixture.slice(-1),
    ...restartReportSettledItemsFixture,
  ]),
};

/** Prototype state `earlier-open`. */
export const EarlierOpen: Story = {
  parameters: {
    ...withReport(restartReportSettledItemsFixture),
    ...appRouteParameters("/settings/general?restart=rst-7d0e55&notice=story"),
  },
};

/** Prototype state `many`. */
export const Many: Story = {
  parameters: withReport([...restartReportManyItemsFixture, ...restartReportSettledItemsFixture]),
};

/** Prototype state `loading`. */
export const Loading: Story = {
  parameters: opened(
    compozyApiMock.get("/api/daemon/restarts", async () => {
      await delay("infinite");
      return HttpResponse.json({ restarts: [] });
    }),
    ...restartHandlers()
  ),
};

/** Prototype state `failed`. */
export const Failed: Story = {
  parameters: opened(
    compozyApiMock.get("/api/daemon/restarts", () =>
      HttpResponse.json({ error: "The restarts are not available" }, { status: 403 })
    ),
    ...restartHandlers()
  ),
};

/** Prototype state `empty`. */
export const Empty: Story = { parameters: opened(...restartHandlers()) };
