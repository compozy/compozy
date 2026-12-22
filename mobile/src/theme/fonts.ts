import { useFonts, type FontFamilyDefinition } from "expo-font";

/** The families that `phone.css` names. Text picks a face with `fontWeight`. */
export const SANS_FONT = "Figtree";
export const MONO_FONT = "Geist Mono";

/**
 * The faces for Expo Go, which has no native font files of its own. A build embeds the same files
 * through the `expo-font` plugin (`app.config.ts`). The `__DEV__` branch keeps the requires out of
 * a release bundle: Metro drops a branch that is false before it collects assets.
 */
function runtimeFonts(): FontFamilyDefinition[] {
  if (__DEV__) {
    return [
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
    ];
  }
  return [];
}

/**
 * True when text can render in its own face. A build answers at once. A load that fails also
 * answers true: the system face is better than an empty screen.
 */
export function useAppFonts(): boolean {
  const [loaded, error] = useFonts(runtimeFonts());
  return !__DEV__ || loaded || error !== null;
}
