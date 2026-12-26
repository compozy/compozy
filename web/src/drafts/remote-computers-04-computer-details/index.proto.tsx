import { useState } from "react";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { toast, Button, StatusCard, CodeBlock, CopyIconButton } from "@compozy/ui";
import { buildLiveUpdateSteps } from "@/systems/computers/lib/ssh-setup-view";
import type { UpdateRunState } from "@/systems/computers/lib/computer-setup-types";
import { providerLoginCommand } from "@/systems/computers/lib/provider-view";

import {
  ComputerDetailsPanel,
  type ComputerDetailsPanelProps,
} from "@/systems/computers/components/computer-details-panel";
import {
  ACCOUNT_PRESETS,
  ACCOUNT_UNADDED_COMPUTERS,
  COMPUTERS_PRO,
  LOCAL_COMPUTER,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import {
  DETAILS_DEVBOX,
  DETAILS_GPU_VM,
  DETAILS_INCOMPATIBLE_MANUAL,
  DETAILS_LONG_VOLUME,
  DETAILS_MINI_BUILD,
  DETAILS_SIGNIN_APPROVAL,
  DETAILS_WORKSTATION,
} from "@/systems/computers/mocks/remote-computers-fixtures-lane-b";

import { ComputersSettingsPage } from "../remote-computers-02-computers/computers-page";

export const meta = definePrototype({
  title: "Computer details",
  spec: "remote-computers",
  surface: "U7",
  route: "/settings/computers",
  states: [
    {
      id: "connected-overview",
      label: "Connected · Capacity, connection check & About",
    },
    {
      id: "needs-attention-diagnosis",
      label: "Needs attention · Linger off with fix command",
    },
    {
      id: "offline-diagnosis",
      label: "Offline · Last seen, 4-hop diagnosis & Retry",
    },
    {
      id: "diagnosis-signin-approval",
      label: "Needs attention · Sign-in hop waiting for approval",
    },
    {
      id: "routes-mismatch",
      label: "Routes · Priority order, In use & different computer warning",
    },
    {
      id: "permissions-readonly",
      label: "Permissions · Effective scopes for this device",
    },
    {
      id: "permissions-editing",
      label: "Permissions · Editing scopes for this device",
    },
    {
      id: "providers-sign-in",
      label: "Providers · Sign in on devbox (remote terminal)",
    },
    {
      id: "incompatible-ssh-update",
      label: "Incompatible · SSH Update steps running",
    },
    {
      id: "incompatible-manual",
      label: "Incompatible · Manual compozy update command",
    },
    {
      id: "long-names-volume",
      label: "Long names & volume · 6 routes and long hostname",
    },
  ],
});

type PanelConfig = Omit<
  ComputerDetailsPanelProps,
  "open" | "onOpenChange" | "onSignInProvider" | "liveUpdateSteps"
> & {
  initialUpdateState?: UpdateRunState;
  initialSignInProviderId?: string;
};

function configFor(state: string): PanelConfig {
  switch (state) {
    case "needs-attention-diagnosis":
      return {
        computer: DETAILS_MINI_BUILD,
        initialTab: "status",
      };
    case "offline-diagnosis":
      return {
        computer: DETAILS_WORKSTATION,
        initialTab: "status",
      };
    case "diagnosis-signin-approval":
      return {
        computer: DETAILS_SIGNIN_APPROVAL,
        initialTab: "status",
      };
    case "routes-mismatch":
      return {
        computer: DETAILS_WORKSTATION,
        initialTab: "routes",
      };
    case "permissions-readonly":
      return {
        computer: DETAILS_DEVBOX,
        initialTab: "permissions",
        editablePermissions: false,
      };
    case "permissions-editing":
      return {
        computer: DETAILS_DEVBOX,
        initialTab: "permissions",
        editablePermissions: true,
      };
    case "providers-sign-in":
      return {
        computer: DETAILS_DEVBOX,
        initialTab: "providers",
        initialSignInProviderId: "codex",
      };
    case "incompatible-ssh-update":
      return {
        computer: DETAILS_GPU_VM,
        initialTab: "update",
        initialUpdateState: "running",
      };
    case "incompatible-manual":
      return {
        computer: DETAILS_INCOMPATIBLE_MANUAL,
        initialTab: "update",
      };
    case "long-names-volume":
      return {
        computer: DETAILS_LONG_VOLUME,
        initialTab: "routes",
      };
    default:
      return {
        computer: DETAILS_DEVBOX,
        initialTab: "status",
      };
  }
}

function DraftPanel({
  config,
  open,
  onOpenChange,
}: {
  config: PanelConfig;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [signInId, setSignInId] = useState(config.initialSignInProviderId);
  const [updateState, setUpdateState] = useState(config.initialUpdateState ?? "idle");
  const provider = config.computer.providers.find(item => item.id === signInId);
  const link = "https://auth.openai.com/device?code=K7M2-9QP4";
  return (
    <ComputerDetailsPanel
      {...config}
      onOpenChange={onOpenChange}
      open={open}
      liveUpdateState={updateState}
      liveUpdateSteps={buildLiveUpdateSteps(
        updateState === "idle"
          ? null
          : {
              setup_id: "preview",
              computer_id: config.computer.id,
              state: updateState,
              step: "install",
              prompt: null,
              error: null,
            },
        config.computer.name
      )}
      onStartUpdate={() => setUpdateState("running")}
      onSignInProvider={item => setSignInId(item.id)}
      providerContent={
        provider ? (
          <StatusCard
            className="border border-line bg-sunken/70 p-3.5 shadow-none"
            data-slot="remote-provider-signin-terminal"
            tone="neutral"
          >
            <StatusCard.Header label={"Remote terminal on " + config.computer.name}>
              <Button
                className="ml-auto"
                onClick={() => setSignInId(undefined)}
                size="xs"
                variant="ghost"
              >
                Close
              </Button>
            </StatusCard.Header>
            <StatusCard.Body className="flex flex-col gap-2.5">
              <CodeBlock
                code={providerLoginCommand(provider) + "\n" + link}
                copyable={false}
                density="compact"
              />
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  onClick={() => toast.message("Sign-in link preview.")}
                  size="xs"
                  variant="secondary"
                >
                  Open browser
                </Button>
                <CopyIconButton
                  copiedLabel="Link copied"
                  copyLabel="Copy sign-in link"
                  value={link}
                />
              </div>
            </StatusCard.Body>
          </StatusCard>
        ) : null
      }
    />
  );
}

export default function ComputerDetailsDraft({ state }: PrototypeProps) {
  const [open, setOpen] = useState(true);
  const config = configFor(state);
  const backdropComputers =
    state === "long-names-volume" ? [DETAILS_LONG_VOLUME, ...COMPUTERS_PRO] : COMPUTERS_PRO;

  return (
    <div className="relative h-dvh w-full overflow-hidden">
      <ComputersSettingsPage
        account={ACCOUNT_PRESETS.pro}
        computers={backdropComputers}
        key={`backdrop-${state}`}
        local={LOCAL_COMPUTER}
        selectedComputerId={open ? config.computer.id : null}
        unadded={ACCOUNT_UNADDED_COMPUTERS}
      />
      <DraftPanel
        key={`panel-${state}`}
        config={config}
        onOpenChange={next => {
          setOpen(next);
          if (!next) toast.message("Details panel closed — switch state to reopen.");
        }}
        open={open}
      />
    </div>
  );
}
