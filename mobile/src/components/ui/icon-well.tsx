import { View } from "react-native";

import { cn } from "@/lib/cn";

import { Icon, type IconComponent } from "./icon";

export interface IconWellProps {
  icon: IconComponent;
  /** `well` marks a request of an agent. `neutral` stands for a thing, such as a computer. */
  tone?: "well" | "neutral";
  size?: number;
}

/** A decorative glyph on a soft tile. The text beside it carries the meaning. */
export function IconWell({ icon, tone = "well", size = 34 }: IconWellProps) {
  return (
    <View
      className={cn(
        "items-center justify-center",
        size >= 40 ? "rounded-field" : "rounded-well",
        tone === "well" ? "bg-well" : "bg-surface-2"
      )}
      style={{ width: size, height: size }}
    >
      <Icon
        icon={icon}
        size={Math.round(size * (tone === "well" ? 0.53 : 0.5))}
        color={tone === "well" ? "well-ink" : "foreground"}
      />
    </View>
  );
}
