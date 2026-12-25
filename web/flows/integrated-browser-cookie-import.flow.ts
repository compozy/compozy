import { defineFlow } from "@protohq/cli/flow";

export const flow = defineFlow({
  title: "Import cookies into a workspace browser profile",
  description:
    "Review the source, target and OS permission before importing. Inspect skipped hosts or retry a denied request.",
  spec: "integrated-browser",
  start: ["settings-healthy", "settings-limit", "settings-disabled"],
  nodes: {
    "settings-healthy": { proto: "integrated-browser-09-settings", state: "healthy" },
    "settings-limit": { proto: "integrated-browser-09-settings", state: "limit" },
    "settings-disabled": { proto: "integrated-browser-09-settings", state: "disabled" },
    "settings-discovering": { proto: "integrated-browser-09-settings", state: "discovering" },
    "settings-source": { proto: "integrated-browser-09-settings", state: "source" },
    "settings-consent": { proto: "integrated-browser-09-settings", state: "consent" },
    "settings-importing": { proto: "integrated-browser-09-settings", state: "importing" },
    "settings-summary": { proto: "integrated-browser-09-settings", state: "summary", end: true },
    "settings-denied": { proto: "integrated-browser-09-settings", state: "denied" },
    "settings-delete": { proto: "integrated-browser-09-settings", state: "delete" },
    "settings-clear": { proto: "integrated-browser-09-settings", state: "clear", end: true },
  },
  edges: [
    [
      "settings-healthy",
      "settings-discovering",
      { on: "Import cookies from another browser…", kind: "overlay" },
    ],
    ["settings-discovering", "settings-source", { on: "Show sources", kind: "overlay" }],
    ["settings-source", "settings-consent", { on: "Review import", kind: "overlay" }],
    ["settings-consent", "settings-importing", { on: "Allow and import", kind: "overlay" }],
    ["settings-consent", "settings-source", { on: "Back", kind: "overlay" }],
    ["settings-importing", "settings-summary", { on: "Show result", kind: "overlay" }],
    ["settings-importing", "settings-denied", { on: "Keychain denies access", kind: "overlay" }],
    ["settings-denied", "settings-source", { on: "Try again", kind: "overlay" }],
    ["settings-limit", "settings-delete", { on: "Delete staging-admin", kind: "overlay" }],
    ["settings-delete", "settings-healthy", { on: "Delete profile", kind: "overlay" }],
    ["settings-disabled", "settings-clear", { on: "Clear cookies and cache", kind: "overlay" }],
  ],
});
