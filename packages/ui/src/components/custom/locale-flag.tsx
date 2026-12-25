import { localeNames, type Locale } from "@compozy/i18n";
import * as React from "react";

import { cn } from "../../lib/utils";

export type LocaleFlagSize = "sm" | "md" | "lg";

export interface LocaleFlagProps extends Omit<React.ComponentProps<"span">, "children"> {
  locale: Locale;
  size?: LocaleFlagSize;
  /**
   * Drops the image role and label when visible text or a parent control
   * already names the language. Defaults to `true`.
   */
  decorative?: boolean;
}

const SIZE_CLASS: Record<LocaleFlagSize, string> = {
  sm: "h-[14px] w-[19px] rounded-[3px]",
  md: "h-[15px] w-5 rounded-[3px]",
  lg: "h-[18px] w-6 rounded-xxs",
};

const US_STRIPE_Y = [0, 2.77, 5.54, 8.31, 11.08, 13.85, 16.62] as const;

const US_STARS: readonly (readonly [number, number])[] = [
  [1.55, 1.5],
  [3.95, 1.5],
  [6.35, 1.5],
  [8.75, 1.5],
  [2.75, 3.15],
  [5.15, 3.15],
  [7.55, 3.15],
  [1.55, 4.8],
  [3.95, 4.8],
  [6.35, 4.8],
  [8.75, 4.8],
  [2.75, 6.45],
  [5.15, 6.45],
  [7.55, 6.45],
  [1.55, 8.1],
  [3.95, 8.1],
  [6.35, 8.1],
  [8.75, 8.1],
];

function UsFlagSvg() {
  return (
    <svg
      aria-hidden="true"
      className="block size-full"
      preserveAspectRatio="xMidYMid slice"
      viewBox="0 0 24 18"
    >
      <rect width="24" height="18" fill="#FFFFFF" />
      {US_STRIPE_Y.map(y => (
        <rect key={y} x="0" y={y} width="24" height="1.39" fill="#B22234" />
      ))}
      <rect x="0" y="0" width="10.4" height="9.7" fill="#3C3B6E" />
      {US_STARS.map(([cx, cy]) => (
        <circle key={`${cx}-${cy}`} cx={cx} cy={cy} r="0.52" fill="#FFFFFF" />
      ))}
    </svg>
  );
}

function BrazilFlagSvg() {
  const clipId = React.useId();
  return (
    <svg
      aria-hidden="true"
      className="block size-full"
      preserveAspectRatio="xMidYMid slice"
      viewBox="0 0 24 18"
    >
      <defs>
        <clipPath id={clipId}>
          <circle cx="12" cy="9" r="3.9" />
        </clipPath>
      </defs>
      <rect width="24" height="18" fill="#009B3A" />
      <polygon points="12,2.1 21.8,9 12,15.9 2.2,9" fill="#FEDF00" />
      <circle cx="12" cy="9" r="3.9" fill="#002776" />
      <g clipPath={`url(#${clipId})`}>
        <path
          d="M7.6 8.35 C10.4 7.25 13.8 7.85 16.5 10.1"
          fill="none"
          stroke="#FFFFFF"
          strokeWidth="1.05"
        />
        <circle cx="12.9" cy="7.35" r="0.3" fill="#FFFFFF" />
        <circle cx="10.4" cy="10.45" r="0.3" fill="#FFFFFF" />
        <circle cx="12" cy="11.05" r="0.34" fill="#FFFFFF" />
        <circle cx="13.55" cy="10.65" r="0.3" fill="#FFFFFF" />
      </g>
    </svg>
  );
}

const FLAG_BY_LOCALE: Record<Locale, () => React.JSX.Element> = {
  en: UsFlagSvg,
  "pt-BR": BrazilFlagSvg,
};

/**
 * Crisp 4:3 country flag mark for a supported display locale, framed with a
 * subtle inset hairline so light flag stripes keep their edge on both themes.
 */
function LocaleFlag({
  locale,
  size = "sm",
  decorative = true,
  className,
  ...props
}: LocaleFlagProps) {
  const Flag = FLAG_BY_LOCALE[locale];
  const a11yProps = decorative
    ? { "aria-hidden": true as const }
    : { role: "img" as const, "aria-label": localeNames[locale] };

  return (
    <span
      data-slot="locale-flag"
      data-locale={locale}
      data-size={size}
      {...a11yProps}
      className={cn(
        "relative inline-flex shrink-0 overflow-hidden select-none",
        SIZE_CLASS[size],
        className
      )}
      {...props}
    >
      <Flag />
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 rounded-[inherit] ring-1 ring-inset ring-line"
      />
    </span>
  );
}

export { LocaleFlag };
