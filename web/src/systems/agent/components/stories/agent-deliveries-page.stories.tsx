import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import { deliveriesResponse } from "../../mocks/delivery-fixtures";
import { primaryAgentFixture } from "../../mocks/fixtures";
import { AgentDeliveriesPage } from "../agent-deliveries/agent-deliveries-page";

const meta: Meta<typeof AgentDeliveriesPage> = {
  title: "systems/agent/components/AgentDeliveriesPage",
  component: AgentDeliveriesPage,
  args: { agent: { ...primaryAgentFixture, label: "Triage Lead" }, state: "idle" },
  parameters: { layout: "padded" },
};

export default meta;
type Story = StoryObj<typeof AgentDeliveriesPage>;

export const BothGroups: Story = {};

export const Empty: Story = {
  parameters: storybookMswParameters({
    agent: [
      compozyApiMock.get("/api/agents/{name}/deliveries", ({ request }) =>
        HttpResponse.json(deliveriesResponse(new URL(request.url), []))
      ),
    ],
  }),
};

export const OneGroupFails: Story = {
  parameters: storybookMswParameters({
    agent: [
      compozyApiMock.get("/api/agents/{name}/deliveries", ({ request }) => {
        const url = new URL(request.url);
        return url.searchParams.get("proof") === "declared"
          ? HttpResponse.json({ error: "busy" }, { status: 500 })
          : HttpResponse.json(deliveriesResponse(url));
      }),
    ],
  }),
};
