import Moon from "lucide-react-native/icons/moon";
import Sun from "lucide-react-native/icons/sun";
import SunMoon from "lucide-react-native/icons/sun-moon";
import { Uniwind, useUniwind } from "uniwind";

import { Icon } from "@/components/ui";

import { GallerySwitch } from "./gallery-switch";

const MODES = {
  system: { label: "System", icon: SunMoon, next: "light" },
  light: { label: "Light", icon: Sun, next: "dark" },
  dark: { label: "Dark", icon: Moon, next: "system" },
} as const;

/** Gallery control: each tap moves to the next theme (System, Light, Dark). */
export function ThemeSwitch() {
  const { theme, hasAdaptiveThemes } = useUniwind();
  const mode = MODES[hasAdaptiveThemes ? "system" : theme === "dark" ? "dark" : "light"];
  return (
    <GallerySwitch
      slot={0}
      label={`Gallery theme: ${mode.label}`}
      onPress={() => Uniwind.setTheme(mode.next)}
    >
      <Icon icon={mode.icon} size={13} color="muted-foreground" />
    </GallerySwitch>
  );
}
