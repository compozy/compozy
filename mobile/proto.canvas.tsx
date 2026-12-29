import type { CanvasProps } from "@protohq/cli";
import { useFonts } from "expo-font";

import { MONO_FONT, SANS_FONT } from "@/theme/fonts";

// Native builds embed these faces. The browser needs them before the first screen.
export function Canvas({ children }: CanvasProps) {
  const [loaded, error] = useFonts([
    {
      fontFamily: SANS_FONT,
      fontDefinitions: [
        {
          path: require("@expo-google-fonts/figtree/400Regular/Figtree_400Regular.ttf"),
          weight: 400,
        },
        {
          path: require("@expo-google-fonts/figtree/500Medium/Figtree_500Medium.ttf"),
          weight: 500,
        },
        {
          path: require("@expo-google-fonts/figtree/600SemiBold/Figtree_600SemiBold.ttf"),
          weight: 600,
        },
      ],
    },
    {
      fontFamily: MONO_FONT,
      fontDefinitions: [
        {
          path: require("@expo-google-fonts/geist-mono/400Regular/GeistMono_400Regular.ttf"),
          weight: 400,
        },
        {
          path: require("@expo-google-fonts/geist-mono/500Medium/GeistMono_500Medium.ttf"),
          weight: 500,
        },
      ],
    },
  ]);
  if (error) throw error;
  return loaded ? children : null;
}
