/**
 * Story fixtures only: monochrome extension marks (`currentColor`, no hex literals, no fetches)
 * that stand in for the extension icon a host passes as `provenance.mark`. Production marks come
 * from the extension manifest, never from this file.
 */
import type { SVGProps } from "react";

type MarkProps = SVGProps<SVGSVGElement>;

/** Sentry mark (path from `web/src/drafts/marketplace/catalog.json`). */
export function SentryMark({ className, ...props }: MarkProps) {
  return (
    <svg
      aria-hidden="true"
      className={className}
      fill="currentColor"
      viewBox="0 0 80 80"
      {...props}
    >
      <path d="M79 72a7.3 7.3 0 0 0 0-7.5L46.4 8A7.2 7.2 0 0 0 40 4.4 7.3 7.3 0 0 0 33.6 8L23.1 26.3l2.6 1.6a51.4 51.4 0 0 1 18.9 18.9 50.4 50.4 0 0 1 6.8 22.7H44a44.3 44.3 0 0 0-5.8-19A43.8 43.8 0 0 0 22 34.2l-2.7-1.5-9.8 17 2.6 1.6a24.9 24.9 0 0 1 12.1 18.2h-17a1.2 1.2 0 0 1-1-.6 1.2 1.2 0 0 1 0-1.3l4.8-8a17.7 17.7 0 0 0-5.4-3.2L1 64.6A7.3 7.3 0 0 0 1 72a7.3 7.3 0 0 0 6.4 3.7h23.2v-3.2a31.3 31.3 0 0 0-4-15.3 31.3 31.3 0 0 0-8.7-9.6l3.7-6.4a38 38 0 0 1 11.3 12.3 38.1 38.1 0 0 1 5.1 19v3h19.7v-3a57.5 57.5 0 0 0-7.8-28.8A57.5 57.5 0 0 0 31.5 24l7.5-13a1.2 1.2 0 0 1 1-.6 1.2 1.2 0 0 1 1 .6l32.7 56.5a1.2 1.2 0 0 1 0 1.2 1.1 1.1 0 0 1-1 .6H65v6.2h7.7a7.1 7.1 0 0 0 6.3-3.7z" />
    </svg>
  );
}

/** Google Sheets spreadsheet grid document mark. */
export function SheetsMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <path
        d="M5.5 2.5h6l4 4v10a1.5 1.5 0 0 1-1.5 1.5h-8.5A1.5 1.5 0 0 1 4 16.5V4a1.5 1.5 0 0 1 1.5-1.5Z"
        stroke="currentColor"
        strokeLinejoin="round"
        strokeWidth="1.4"
      />
      <path d="M11.5 2.5V6.5h4" stroke="currentColor" strokeLinejoin="round" strokeWidth="1.4" />
      <rect
        height="5.5"
        rx="0.75"
        stroke="currentColor"
        strokeWidth="1.2"
        width="7"
        x="6.5"
        y="9.5"
      />
      <path d="M6.5 12.25h7M10 9.5v5.5" stroke="currentColor" strokeWidth="1.2" />
    </svg>
  );
}

/** Stripe tilted S-monogram mark. */
export function StripeMark({ className, ...props }: MarkProps) {
  return (
    <svg
      aria-hidden="true"
      className={className}
      fill="currentColor"
      viewBox="0 0 20 20"
      {...props}
    >
      <path d="M9.22 7.55c0-.67.55-.93 1.47-.93 1.32 0 2.98.4 4.3 1.11V3.68A11.4 11.4 0 0 0 10.7 2.9c-3.5 0-5.83 1.83-5.83 4.89 0 4.77 6.56 4.01 6.56 6.07 0 .8-.69 1.06-1.66 1.06-1.44 0-3.28-.59-4.74-1.39v4.1a12.06 12.06 0 0 0 4.74.98c3.59 0 6.06-1.78 6.06-4.88-.01-5.15-6.61-4.24-6.61-6.18Z" />
    </svg>
  );
}

/** Meta Ads continuous loop mark. */
export function MetaMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <path
        d="M3.2 12.6c0-2.6 1.6-6.1 3.7-6.1 1.4 0 2.3 1.3 3.1 2.9.8-1.6 1.7-2.9 3.1-2.9 2.1 0 3.7 3.5 3.7 6.1 0 1.6-.9 2.7-2.2 2.7-1.4 0-2.4-1.1-3.8-3.4l-.8-1.3-.8 1.3c-1.4 2.3-2.4 3.4-3.8 3.4-1.3 0-2.2-1.1-2.2-2.7Z"
        stroke="currentColor"
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth="1.65"
      />
    </svg>
  );
}

/** HubSpot sprocket node mark. */
export function HubSpotMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <circle cx="11" cy="11" r="3.4" stroke="currentColor" strokeWidth="1.6" />
      <circle cx="11" cy="3.8" fill="currentColor" r="1.5" />
      <circle cx="16.5" cy="14.6" fill="currentColor" r="1.5" />
      <circle cx="4.5" cy="14.2" fill="currentColor" r="1.8" />
      <path
        d="M11 5.3v2.3M13.9 12.8l1.6 1M8.2 12.5 5.9 13.5"
        stroke="currentColor"
        strokeLinecap="round"
        strokeWidth="1.5"
      />
    </svg>
  );
}

/** Cloud cost / AWS cloud + arc mark. */
export function AwsMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <path
        d="M6.2 12.5h8.1a2.7 2.7 0 0 0 .3-5.38A4.2 4.2 0 0 0 6.5 6.4a3.1 3.1 0 0 0-.3 6.1Z"
        stroke="currentColor"
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth="1.45"
      />
      <path
        d="M3.5 15.3c3.9 2.2 9.1 2.2 13 0M15.1 14.4l1.7.6-.5 1.8"
        stroke="currentColor"
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth="1.45"
      />
    </svg>
  );
}

/** Weather sun-and-horizon mark. */
export function WeatherMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <circle cx="10" cy="10" r="3.5" stroke="currentColor" strokeWidth="1.5" />
      <path
        d="M10 2.75v1.75M10 15.5v1.75M2.75 10h1.75M15.5 10h1.75M4.9 4.9l1.25 1.25M13.85 13.85l1.25 1.25M15.1 4.9l-1.25 1.25M6.15 13.85 4.9 15.1"
        stroke="currentColor"
        strokeLinecap="round"
        strokeWidth="1.5"
      />
    </svg>
  );
}

/** Calendar grid tile mark. */
export function CalendarMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <rect
        height="13"
        rx="2.5"
        stroke="currentColor"
        strokeWidth="1.5"
        width="14"
        x="3"
        y="4.25"
      />
      <path
        d="M6.75 2.5v3M13.25 2.5v3M3 8.25h14"
        stroke="currentColor"
        strokeLinecap="round"
        strokeWidth="1.5"
      />
      <circle cx="7.25" cy="12" fill="currentColor" r="1.15" />
      <circle cx="10" cy="12" fill="currentColor" r="1.15" />
      <circle cx="12.75" cy="12" fill="currentColor" r="1.15" />
    </svg>
  );
}

/** Shipping / carrier parcel cube mark. */
export function ShippingMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <path
        d="M10 2.5 16.5 6.2v7.6L10 17.5l-6.5-3.7V6.2L10 2.5Z"
        stroke="currentColor"
        strokeLinejoin="round"
        strokeWidth="1.45"
      />
      <path
        d="M3.5 6.2 10 9.9l6.5-3.7M10 9.9v7.6M6.8 4.4l6.4 3.6"
        stroke="currentColor"
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth="1.35"
      />
    </svg>
  );
}

/** Buffer stacked layers mark. */
export function BufferMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <path
        d="M10 3.2 17 6.8 10 10.4 3 6.8 10 3.2Z"
        fill="currentColor"
        fillOpacity="0.2"
        stroke="currentColor"
        strokeLinejoin="round"
        strokeWidth="1.4"
      />
      <path
        d="m3.5 10.3 6.5 3.4 6.5-3.4M3.5 13.7 10 17.1l6.5-3.4"
        stroke="currentColor"
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth="1.45"
      />
    </svg>
  );
}

/** Places / Maps pin mark. */
export function PlacesMark({ className, ...props }: MarkProps) {
  return (
    <svg aria-hidden="true" className={className} fill="none" viewBox="0 0 20 20" {...props}>
      <path
        d="M10 17.25s5.25-4.35 5.25-8.5a5.25 5.25 0 1 0-10.5 0c0 4.15 5.25 8.5 5.25 8.5Z"
        stroke="currentColor"
        strokeLinejoin="round"
        strokeWidth="1.5"
      />
      <circle cx="10" cy="8.75" r="1.8" stroke="currentColor" strokeWidth="1.45" />
    </svg>
  );
}
