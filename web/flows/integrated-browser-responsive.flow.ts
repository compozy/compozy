import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Check the checkout layout",
  description: "Choose a preset, rotate it, and correct invalid dimensions.",
  spec: "integrated-browser",
  start: ["tab-desktop"],
  nodes: {
    "tab-desktop": { proto: "integrated-browser-03-tab", state: "desktop" },
    "devices-phone": { proto: "integrated-browser-04-devices", state: "phone" },
    "devices-landscape": { proto: "integrated-browser-04-devices", state: "landscape" },
    "devices-tablet": { proto: "integrated-browser-04-devices", state: "tablet" },
    "devices-desktop": { proto: "integrated-browser-04-devices", state: "desktop" },
    "devices-freeform": { proto: "integrated-browser-04-devices", state: "freeform" },
    "devices-locked": { proto: "integrated-browser-04-devices", state: "locked" },
    "devices-invalid": { proto: "integrated-browser-04-devices", state: "invalid" },
    "devices-fill": { proto: "integrated-browser-04-devices", state: "fill", end: true },
  },
  edges: [
    ["tab-desktop", "devices-phone", { on: "Device toolbar" }],
    ["devices-phone", "devices-landscape", { on: "Rotate", kind: "overlay" }],
    ["devices-landscape", "devices-tablet", { on: "iPad Air", kind: "overlay" }],
    ["devices-tablet", "devices-desktop", { on: "Laptop", kind: "overlay" }],
    ["devices-desktop", "devices-freeform", { on: "Drag the viewport edge", kind: "overlay" }],
    ["devices-freeform", "devices-locked", { on: "Lock aspect ratio", kind: "overlay" }],
    ["devices-freeform", "devices-invalid", { on: "Enter 5000 for the width", kind: "overlay" }],
    ["devices-invalid", "devices-freeform", { on: "Correct the width", kind: "overlay" }],
    ["devices-locked", "devices-fill", { on: "Fill", kind: "overlay" }],
  ],
});
