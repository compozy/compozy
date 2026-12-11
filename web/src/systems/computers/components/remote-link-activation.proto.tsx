import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { REMOTE_LINK_ACTIVATION_FIXTURE } from "../mocks/remote-link-activation";
import { RemoteLinkActivation } from "./remote-link-activation";

export const meta = definePrototype({
  title: "Remote link activation",
  route: "/settings/computers",
  surface: "Remote access",
  states: [
    { id: "settings", label: "Computers settings" },
    { id: "dialog", label: "Move access dialog" },
  ],
});

const ignore = () => undefined;

export default function RemoteLinkActivationPrototype({ state }: PrototypeProps) {
  return (
    <RemoteLinkActivation
      activation={REMOTE_LINK_ACTIVATION_FIXTURE}
      inSettings={state === "settings"}
      onCancel={state === "settings" ? ignore : undefined}
    />
  );
}
