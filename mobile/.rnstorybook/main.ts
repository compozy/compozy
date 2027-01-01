import type { StorybookConfig } from "@storybook/react-native";

const main: StorybookConfig = {
  stories: ["../src/**/*.stories.?(ts|tsx)"],
  // The app tokens own the background (preview.tsx), so the Backgrounds panel stays off.
  features: { ondeviceBackgrounds: false },
  storySorts: [
    {
      order: [
        "Screens",
        [
          "Sign-in",
          "Tab bar",
          "Needs you",
          "Permission card",
          "Question card",
          "Request",
          "Sessions",
          "Session",
          "Agent messages",
          "Transcript parts",
          "New session",
          "Computers",
          "App lock",
          "Paywall",
          "Set up your computer",
          "Account sheet",
          "Settings",
          "Language",
          "Notification settings",
          "Notification prompt",
          "Notifications",
          "Devices",
          "Delete account",
        ],
        "Primitives",
      ],
    },
  ],
};

export default main;
