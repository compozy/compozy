import { localeNames, type Locale } from "@compozy/i18n";
import type { ComponentType } from "react";
import { View } from "react-native";
import Svg, { Circle, ClipPath, Defs, G, Path, Polygon, Rect } from "react-native-svg";

import { cn } from "@/lib/cn";

export type LocaleFlagSize = "sm" | "md" | "lg";

export interface LocaleFlagProps {
  locale: Locale;
  size?: LocaleFlagSize;
  /** Off when no text beside the flag names the language. */
  decorative?: boolean;
}

const SIZE_CLASS: Record<LocaleFlagSize, string> = {
  sm: "h-[14px] w-[19px] rounded-[3px]",
  md: "h-[15px] w-5 rounded-[3px]",
  lg: "h-[18px] w-6 rounded-xxs",
};

const US_STRIPE_Y = [0, 2.77, 5.54, 8.31, 11.08, 13.85, 16.62];

/** Rows of stars: the height, and the position of each star. */
const US_STAR_ROWS: readonly (readonly [number, readonly number[]])[] = [
  [1.5, [1.55, 3.95, 6.35, 8.75]],
  [3.15, [2.75, 5.15, 7.55]],
  [4.8, [1.55, 3.95, 6.35, 8.75]],
  [6.45, [2.75, 5.15, 7.55]],
  [8.1, [1.55, 3.95, 6.35, 8.75]],
];

const CANVAS = {
  width: "100%",
  height: "100%",
  viewBox: "0 0 24 18",
  preserveAspectRatio: "xMidYMid slice",
} as const;

// The colors of a flag are fixed, so they are not theme tokens. The geometry is the one of
// `packages/ui/src/components/custom/locale-flag.tsx`, which renders DOM.
function UsFlag() {
  return (
    <Svg {...CANVAS}>
      <Rect width={24} height={18} fill="#FFFFFF" />
      {US_STRIPE_Y.map(y => (
        <Rect key={y} x={0} y={y} width={24} height={1.39} fill="#B22234" />
      ))}
      <Rect x={0} y={0} width={10.4} height={9.7} fill="#3C3B6E" />
      {US_STAR_ROWS.flatMap(([cy, row]) =>
        row.map(cx => <Circle key={`${cx}-${cy}`} cx={cx} cy={cy} r={0.52} fill="#FFFFFF" />)
      )}
    </Svg>
  );
}

function BrazilFlag() {
  return (
    <Svg {...CANVAS}>
      <Defs>
        {/* An ID belongs to one Svg, so two flags on a screen do not share it. */}
        <ClipPath id="globe">
          <Circle cx={12} cy={9} r={3.9} />
        </ClipPath>
      </Defs>
      <Rect width={24} height={18} fill="#009B3A" />
      <Polygon points="12,2.1 21.8,9 12,15.9 2.2,9" fill="#FEDF00" />
      <Circle cx={12} cy={9} r={3.9} fill="#002776" />
      <G clipPath="url(#globe)">
        <Path
          d="M7.6 8.35 C10.4 7.25 13.8 7.85 16.5 10.1"
          fill="none"
          stroke="#FFFFFF"
          strokeWidth={1.05}
        />
        <Circle cx={12.9} cy={7.35} r={0.3} fill="#FFFFFF" />
        <Circle cx={10.4} cy={10.45} r={0.3} fill="#FFFFFF" />
        <Circle cx={12} cy={11.05} r={0.34} fill="#FFFFFF" />
        <Circle cx={13.55} cy={10.65} r={0.3} fill="#FFFFFF" />
      </G>
    </Svg>
  );
}

const FLAG: Record<Locale, ComponentType> = { en: UsFlag, "pt-BR": BrazilFlag };

/**
 * The flag of a language of the app. A hairline inside its edge keeps the white stripes visible in
 * both themes.
 */
export function LocaleFlag({ locale, size = "sm", decorative = true }: LocaleFlagProps) {
  const Flag = FLAG[locale];
  return (
    <View
      className={cn("shrink-0 overflow-hidden", SIZE_CLASS[size])}
      accessible={!decorative}
      accessibilityRole={decorative ? undefined : "image"}
      accessibilityLabel={decorative ? undefined : localeNames[locale]}
      accessibilityElementsHidden={decorative}
      importantForAccessibility={decorative ? "no-hide-descendants" : "yes"}
    >
      <Flag />
      <View
        pointerEvents="none"
        className={cn("absolute inset-0 border border-line", SIZE_CLASS[size])}
      />
    </View>
  );
}
