import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { pageKeyFixture, signingContextFixture } from "@/systems/credentials/mocks/fixtures";

import {
  CREDENTIAL_SESSION_ID,
  SESSION_CREDENTIAL_STATES,
} from "../../mocks/session-credential-fixtures";
import {
  SessionCredentialDockView,
  type SessionCredentialDockViewProps,
} from "../session-credential-dock-view";

const canApprove: SessionCredentialDockViewProps["device"] = {
  context: signingContextFixture(),
  key: pageKeyFixture(),
  offer: null,
};

const meta: Meta<typeof SessionCredentialDockView> = {
  title: "systems/session/components/SessionCredentialDockView",
  component: SessionCredentialDockView,
  parameters: {
    docs: {
      description: {
        component:
          "Passwords that agents ask for, on the composer's top edge. The dock folds and has no way to dismiss a request.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex max-w-3xl flex-col p-8 text-fg">
        <Story />
        <div className="h-20 rounded-lg border border-line bg-canvas" />
      </div>
    ),
  ],
  args: {
    items: SESSION_CREDENTIAL_STATES.one(),
    sessionId: CREDENTIAL_SESSION_ID,
    device: canApprove,
    offline: false,
    canAnswer: true,
    onApprove: fn(),
    onDeny: fn(),
    onLeave: fn(),
    onSetUp: fn(),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const OneTimeCode: Story = {};

/** The second request comes from a subagent. Only the open one has a decision. */
export const TwoRequests: Story = { args: { items: SESSION_CREDENTIAL_STATES.two() } };

/** Two fields, a plain variable and a time that the agent asked for. */
export const CommandWithFields: Story = { args: { items: SESSION_CREDENTIAL_STATES.database() } };

/** The operator clicked Run again on a saved command, so the request does not name the agent. */
export const AskedByOperator: Story = { args: { items: SESSION_CREDENTIAL_STATES.runAgain() } };

export const HiddenPrompt: Story = { args: { items: SESSION_CREDENTIAL_STATES.prompt() } };

export const SystemCheck: Story = { args: { items: SESSION_CREDENTIAL_STATES.checking() } };

export const Sending: Story = { args: { items: SESSION_CREDENTIAL_STATES.sending() } };

export const ResultNotKnown: Story = { args: { items: SESSION_CREDENTIAL_STATES.unknown() } };

export const WrongClock: Story = { args: { items: SESSION_CREDENTIAL_STATES.clock() } };

export const NewerVersion: Story = { args: { items: SESSION_CREDENTIAL_STATES.newerVersion() } };

/** This device can be set up. Deny stays. */
export const DeviceNotSetUp: Story = {
  args: {
    device: {
      context: signingContextFixture({ this_device: [] }),
      key: null,
      offer: { kind: "set-up", confirm: "device" },
    },
  },
};

export const BrowserWithoutKey: Story = {
  args: {
    device: {
      context: signingContextFixture({ this_device: [] }),
      key: null,
      offer: { kind: "no-device-key", app: false },
    },
  },
};

export const AppWithoutKey: Story = {
  args: {
    device: {
      context: signingContextFixture({ this_device: [] }),
      key: null,
      offer: { kind: "no-device-key", app: true },
    },
  },
};

export const Offline: Story = { args: { offline: true } };

export const ReadOnly: Story = { args: { canAnswer: false } };

export const Approved: Story = { args: { items: SESSION_CREDENTIAL_STATES.approved() } };
