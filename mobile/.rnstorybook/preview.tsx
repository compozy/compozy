import "../global.css";

import type { Preview } from "@storybook/react-native";

import { createMemoryStore } from "@/data/key-value-store";
import { applySavedLanguage } from "@/features/language/language-device";
import { GalleryFrame } from "@/gallery/gallery-frame";

// The gallery starts in the language of the phone at each launch.
applySavedLanguage(createMemoryStore());

const preview: Preview = {
  decorators: [
    (Story, { parameters }) => (
      <GalleryFrame screen={parameters.gallery === "screen"}>
        <Story />
      </GalleryFrame>
    ),
  ],
  parameters: {
    layout: "fullscreen",
    // Stories draw under the status bar and apply the insets themselves, as in the app.
    noSafeArea: true,
  },
};

export default preview;
