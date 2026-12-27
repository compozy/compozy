import { definePrototype } from "@protohq/cli";
// Proto 0.3.10 detects an Expo app from a runtime import. A re-export alone misses the route table.
import "@protohq/cli/expo";

export { ExpoApp as default } from "@protohq/cli/expo";

export const meta = definePrototype({
  title: "App",
  states: [
    { id: "computers", label: "Connected and offline computers", route: "/computers" },
    { id: "sessions", label: "Sessions by computer", route: "/sessions" },
    { id: "needs-you", label: "Requests for approval", route: "/needs-you" },
    {
      id: "session",
      label: "Partner replay analysis",
      route: "/session?computer=cmp_studio&workspace=ws_platform&session=ses_replay",
    },
    {
      id: "attachment",
      label: "Session with an error rate chart",
      route: "/session?computer=cmp_studio&workspace=ws_storefront&session=ses_images",
    },
    { id: "settings", label: "Account and phone settings", route: "/settings" },
    { id: "devices", label: "Phones, computers and browsers", route: "/settings/devices" },
    { id: "language", label: "Language selection", route: "/language" },
    { id: "account", label: "Account actions", route: "/account" },
    { id: "sign-in", label: "Sign-in options", route: "/sign-in" },
  ],
});
