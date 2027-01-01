import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse, delay, http, type HttpHandler } from "msw";
import { useEffect } from "react";
import { fn } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { CenteredSurface } from "@/storybook/story-layout";

import {
  restartHandlers,
  restartImpactFixture,
  restartImpactManyFixture,
  restartImpactQuietFixture,
  settingsUpdateBothAvailableFixture,
} from "../../mocks";
import { restartDialogStore } from "../../stores/restart-dialog-store";
import type { RestartAction, RestartImpact } from "../../types";
import { RestartDialogHost } from "../restart-dialog-host";
import { RestartImpactDialog } from "../restart-impact-dialog";

const updateHandler = compozyApiMock.get("/api/settings/update", () =>
  HttpResponse.json(settingsUpdateBothAvailableFixture)
);

function withHandlers(...handlers: HttpHandler[]) {
  return storybookMswParameters({ settings: [...handlers, updateHandler] });
}

/** The dialog of this computer, opened the way the menubar and Settings open it. */
function OpenedHost({ action }: { action: RestartAction }) {
  useEffect(() => {
    restartDialogStore.trigger.restartDialogOpened({ action });
    return () => restartDialogStore.trigger.restartDialogReset();
  }, [action]);
  return <RestartDialogHost />;
}

const meta = {
  title: "systems/settings/components/RestartDialog",
  component: OpenedHost,
  parameters: { layout: "fullscreen", ...withHandlers(...restartHandlers()) },
  args: { action: "update" },
  render: args => (
    <CenteredSurface>
      <OpenedHost {...args} />
    </CenteredSurface>
  ),
} satisfies Meta<typeof OpenedHost>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Prototype state `update`. */
export const Update: Story = {};

/** Prototype state `restart`. */
export const Restart: Story = { args: { action: "restart" } };

/** Prototype state `nothing-running`. */
export const NothingRunning: Story = {
  parameters: withHandlers(...restartHandlers({ impact: restartImpactQuietFixture })),
};

/** Prototype state `many`. */
export const Many: Story = {
  parameters: withHandlers(...restartHandlers({ impact: restartImpactManyFixture })),
};

/** Prototype state `other-profiles`. */
export const OtherProfiles: Story = {
  parameters: withHandlers(
    ...restartHandlers({ impact: { ...restartImpactFixture, hidden: { items: 2 } } })
  ),
};

const startedLater: RestartImpact["items"][number] = {
  ...restartImpactFixture.items[0]!,
  id: "term_bun_build",
  label: "bun run build",
};

/** One build starts after the first read. */
function changedImpactHandler() {
  let reads = 0;
  return compozyApiMock.get("/api/daemon/restart-impact", () => {
    reads += 1;
    return HttpResponse.json(
      reads === 1
        ? restartImpactFixture
        : {
            ...restartImpactFixture,
            counts: { ...restartImpactFixture.counts, ends: 2 },
            items: [startedLater, ...restartImpactFixture.items],
          }
    );
  });
}

/** Prototype state `changed`. The new build arrives with the next read. */
export const Changed: Story = {
  parameters: withHandlers(changedImpactHandler(), ...restartHandlers()),
};

/** Prototype state `loading`. */
export const Loading: Story = {
  parameters: withHandlers(
    compozyApiMock.get("/api/daemon/restart-impact", async () => {
      await delay("infinite");
      return HttpResponse.json(restartImpactFixture);
    }),
    ...restartHandlers()
  ),
};

/** Prototype state `failed`. */
export const Failed: Story = {
  parameters: withHandlers(
    http.get("*/api/daemon/restart-impact", () =>
      HttpResponse.json({ error: "could not read the running work" }, { status: 500 })
    ),
    ...restartHandlers()
  ),
};

const LINKED = { id: "gpu-vm", name: "GPU VM" };

function LinkedComputerDialog() {
  return (
    <CenteredSurface>
      <RestartImpactDialog
        onNow={fn(async () => undefined)}
        onOpenChange={fn()}
        open
        target={{ computer: LINKED, request: { action: "update", targets: ["runtime"] } }}
      />
    </CenteredSurface>
  );
}

/** Prototype state `linked-computer`. */
export const LinkedComputer: Story = {
  parameters: withHandlers(
    http.get(`*/c/${LINKED.id}/api/daemon/restart-impact`, () =>
      HttpResponse.json(restartImpactFixture)
    ),
    http.get(`*/c/${LINKED.id}/api/daemon/scheduled-restarts`, () =>
      HttpResponse.json({ scheduled_restart: null })
    )
  ),
  render: LinkedComputerDialog,
};

/** Prototype state `linked-older`. */
export const LinkedOlder: Story = {
  parameters: withHandlers(
    http.get(`*/c/${LINKED.id}/api/daemon/*`, () =>
      HttpResponse.json({ error: "not found" }, { status: 404 })
    )
  ),
  render: LinkedComputerDialog,
};
