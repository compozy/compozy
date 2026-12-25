import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { DeviceToolbar } from "../integrated-browser-shared/devices";
import { BrowserScene } from "../integrated-browser-shared/window";

export const meta = definePrototype({
  title: "Device toolbar",
  spec: "integrated-browser",
  surface: "S3",
  route: "/browser/brw_checkout",
  roles: ["operator", "viewer"],
  states: [
    { id: "phone", label: "iPhone 14 Pro Max" },
    { id: "landscape", label: "Landscape orientation" },
    { id: "tablet", label: "iPad Air" },
    { id: "desktop", label: "Laptop" },
    { id: "freeform", label: "Responsive · Drag the edges" },
    { id: "locked", label: "Locked aspect ratio" },
    { id: "invalid", label: "Width exceeds the limit" },
    { id: "fill", label: "Fill the window" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return (
    <BrowserScene key={state + role} state={state} viewer={role === "viewer"} mode="devices">
      <DeviceToolbar state={state} viewer={role === "viewer"} />
    </BrowserScene>
  );
}
