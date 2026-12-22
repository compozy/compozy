import Bot from "lucide-react-native/icons/bot";
import Terminal from "lucide-react-native/icons/terminal";
import { Fragment, useId } from "react";
import { View } from "react-native";
import Svg, { Defs, G, Path, RadialGradient, Stop } from "react-native-svg";

import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

import { Icon } from "./icon";
import { PROVIDER_MARKS } from "./provider-mark-paths";

export interface ProviderMarkProps {
  /** A provider kind of the daemon, such as `claude` or `codex`. */
  provider: string | null;
  size?: number;
  /** A faded mark, for a row whose computer is offline. */
  muted?: boolean;
}

/** The mark of a provider in its brand ink. Decorative: the text beside it names the model. */
export function ProviderMark({ provider, size = 15, muted = false }: ProviderMarkProps) {
  const id = useId();
  const ink = useThemeColor("foreground");
  const kind = provider?.trim().toLowerCase() ?? "";
  const mark = PROVIDER_MARKS[kind];

  if (!mark) {
    const glyph = kind === "ollama" ? Terminal : Bot;
    return <Icon icon={glyph} size={size} color={muted ? "subtle" : "foreground"} />;
  }

  const drawn = size * (mark.scale ?? 1);
  return (
    <View
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
      className={cn("items-center justify-center", muted && "opacity-50")}
      style={{ width: size, height: size }}
    >
      <Svg width={drawn} height={drawn} viewBox={mark.viewBox}>
        {mark.paths.map((path, index) => {
          const glow = path.glow;
          const glowId = `${id}-${index}`;
          return (
            // The paths of one mark never change order.
            <Fragment key={index}>
              {glow && (
                <Defs>
                  <RadialGradient
                    id={glowId}
                    cx={glow.cx}
                    cy={glow.cy}
                    r={glow.r}
                    gradientUnits="userSpaceOnUse"
                  >
                    <Stop offset={0.35} stopColor={glow.color} stopOpacity={1} />
                    <Stop offset={1} stopColor={glow.color} stopOpacity={0} />
                  </RadialGradient>
                </Defs>
              )}
              <G transform={path.transform}>
                <Path
                  d={path.d}
                  fill={glow ? `url(#${glowId})` : (path.fill ?? ink)}
                  fillOpacity={path.opacity}
                  fillRule={path.evenOdd ? "evenodd" : "nonzero"}
                />
              </G>
            </Fragment>
          );
        })}
      </Svg>
    </View>
  );
}
