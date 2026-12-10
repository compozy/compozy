/**
 * Deterministic visual assets for the "Release checks" catalog screens.
 * Uses real PNG/JPEG captures copied into `swarm-shared/assets/` plus crisp
 * `image/svg+xml` mockups for mobile store screenshots and before/after diffs.
 * SVG art stays strictly inside data-URI payloads (never CSS inline literals).
 */
import desktopShot from "../assets/s-desktops.jpg";
import filesShot from "../assets/s-files.jpg";
import tasksShot from "../assets/s-tasks.jpg";

function svgDataUri(svg: string): string {
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg.trim())}`;
}

/** Mobile checkout screen v2.4 (after) for 1.6:1 media strip cards. */
export const CHECKOUT_AFTER_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="750" viewBox="0 0 1200 750">
  <rect width="1200" height="750" fill="#141416"/>
  <rect x="340" y="34" width="520" height="682" rx="34" fill="#1c1c1f" stroke="#2f2f35" stroke-width="2"/>
  <rect x="520" y="54" width="160" height="10" rx="5" fill="#2b2b30"/>
  <text x="380" y="114" fill="#a0a0a8" font-family="system-ui, sans-serif" font-size="16" font-weight="500">v2.4 · Checkout sheet</text>
  <text x="380" y="152" fill="#ffffff" font-family="system-ui, sans-serif" font-size="26" font-weight="600">Annual Pro Plan</text>
  <rect x="670" y="128" width="150" height="30" rx="15" fill="#1e342c"/>
  <text x="698" y="148" fill="#34d399" font-family="system-ui, sans-serif" font-size="14" font-weight="600">Save 20% yearly</text>
  <rect x="380" y="180" width="440" height="162" rx="14" fill="#232327" stroke="#38383f"/>
  <text x="404" y="218" fill="#d4d4d8" font-family="system-ui, sans-serif" font-size="18">Seat subscription (12 mo)</text>
  <text x="720" y="218" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="18" font-weight="600">$144.00</text>
  <text x="404" y="256" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16">Estimated tax</text>
  <text x="738" y="256" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16">$11.52</text>
  <line x1="404" y1="280" x2="796" y2="280" stroke="#38383f"/>
  <text x="404" y="318" fill="#ffffff" font-family="system-ui, sans-serif" font-size="19" font-weight="600">Total due today</text>
  <text x="714" y="318" fill="#ffffff" font-family="system-ui, sans-serif" font-size="19" font-weight="600">$155.52</text>
  <rect x="380" y="366" width="440" height="64" rx="12" fill="#232327"/>
  <text x="404" y="404" fill="#e4e4e7" font-family="system-ui, sans-serif" font-size="16">Apple Pay · Visa •••• 4242</text>
  <rect x="380" y="540" width="440" height="58" rx="29" fill="#f5f5f5"/>
  <text x="528" y="576" fill="#0a0a0a" font-family="system-ui, sans-serif" font-size="18" font-weight="600">Confirm &amp; Pay $155.52</text>
  <text x="380" y="636" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="14">Includes 14-day refund window · Renews Dec 2027</text>
</svg>
`);

/** Full-bleed landscape checkout v2.3 (before) for compare stage: no empty margins. */
export const COMPARE_CHECKOUT_BEFORE_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="960" height="320" viewBox="0 0 960 320">
  <rect width="960" height="320" fill="#18181b"/>
  <rect x="24" y="20" width="444" height="280" rx="18" fill="#202024" stroke="#303036" stroke-width="2"/>
  <text x="48" y="64" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16" font-weight="500">v2.3 · Checkout sheet</text>
  <text x="48" y="102" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="26" font-weight="600">Annual Pro Plan</text>
  <rect x="48" y="126" width="396" height="104" rx="12" fill="#27272c" stroke="#34343b"/>
  <text x="68" y="162" fill="#d4d4d8" font-family="system-ui, sans-serif" font-size="18">Seat subscription (12 mo)</text>
  <text x="352" y="162" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="18" font-weight="600">$144.00</text>
  <line x1="68" y1="180" x2="424" y2="180" stroke="#34343b"/>
  <text x="68" y="210" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16">Estimated tax</text>
  <text x="368" y="210" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16">$11.52</text>
  <text x="48" y="268" fill="#71717a" font-family="system-ui, sans-serif" font-size="14">Renews automatically · Cancel in App Store</text>
  <rect x="492" y="20" width="444" height="280" rx="18" fill="#202024" stroke="#303036" stroke-width="2"/>
  <text x="518" y="64" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16" font-weight="500">Payment method</text>
  <rect x="518" y="86" width="392" height="54" rx="10" fill="#27272c"/>
  <text x="540" y="119" fill="#d4d4d8" font-family="system-ui, sans-serif" font-size="17">Card ending 4242 · Visa</text>
  <rect x="518" y="156" width="392" height="46" rx="10" fill="#2a2a30"/>
  <text x="540" y="185" fill="#8b8b95" font-family="system-ui, sans-serif" font-size="15">Promo code (optional)</text>
  <rect x="518" y="224" width="250" height="50" rx="25" fill="#d4d4d8"/>
  <text x="576" y="255" fill="#111113" font-family="system-ui, sans-serif" font-size="17" font-weight="600">Pay $155.52</text>
</svg>
`);

/** Full-bleed landscape checkout v2.4 (after) for compare stage: annual pill, clear total, full-width CTA. */
export const COMPARE_CHECKOUT_AFTER_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="960" height="320" viewBox="0 0 960 320">
  <rect width="960" height="320" fill="#18181b"/>
  <rect x="24" y="20" width="444" height="280" rx="18" fill="#202024" stroke="#3a3a42" stroke-width="2"/>
  <text x="48" y="64" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16" font-weight="500">v2.4 · Checkout sheet</text>
  <text x="48" y="102" fill="#ffffff" font-family="system-ui, sans-serif" font-size="26" font-weight="600">Annual Pro Plan</text>
  <rect x="288" y="76" width="156" height="32" rx="16" fill="#1e342c"/>
  <text x="308" y="97" fill="#34d399" font-family="system-ui, sans-serif" font-size="14" font-weight="600">Save 20% yearly</text>
  <rect x="48" y="126" width="396" height="128" rx="12" fill="#27272c" stroke="#3c3c44"/>
  <text x="68" y="158" fill="#d4d4d8" font-family="system-ui, sans-serif" font-size="17">Seat subscription (12 mo)</text>
  <text x="352" y="158" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="17" font-weight="600">$144.00</text>
  <text x="68" y="190" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="15">Estimated tax</text>
  <text x="368" y="190" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="15">$11.52</text>
  <line x1="68" y1="206" x2="424" y2="206" stroke="#3c3c44"/>
  <text x="68" y="236" fill="#ffffff" font-family="system-ui, sans-serif" font-size="18" font-weight="600">Total due today</text>
  <text x="348" y="236" fill="#ffffff" font-family="system-ui, sans-serif" font-size="18" font-weight="600">$155.52</text>
  <text x="48" y="280" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="14">14-day refund window · Renews Dec 2027</text>
  <rect x="492" y="20" width="444" height="280" rx="18" fill="#202024" stroke="#3a3a42" stroke-width="2"/>
  <text x="518" y="64" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16" font-weight="500">Express payment</text>
  <rect x="518" y="86" width="392" height="58" rx="12" fill="#27272c" stroke="#3c3c44"/>
  <text x="540" y="121" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="17" font-weight="500">Apple Pay · Visa •••• 4242</text>
  <rect x="518" y="160" width="392" height="44" rx="10" fill="#22272c" stroke="#30414d"/>
  <text x="540" y="187" fill="#93c5fd" font-family="system-ui, sans-serif" font-size="14" font-weight="500">Promo ANNUAL20 applied (-$36.00/yr)</text>
  <rect x="518" y="222" width="392" height="52" rx="26" fill="#f4f4f5"/>
  <text x="614" y="254" fill="#0a0a0a" font-family="system-ui, sans-serif" font-size="18" font-weight="600">Confirm &amp; Pay $155.52</text>
</svg>
`);

/** Onboarding hero captured on iPhone 15 (compact full-bleed landscape crop for compare). */
export const ONBOARDING_SMALL_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="640" height="320" viewBox="0 0 640 320">
  <rect width="640" height="320" fill="#17171a"/>
  <rect x="20" y="18" width="600" height="284" rx="20" fill="#202025" stroke="#32323a" stroke-width="2"/>
  <rect x="44" y="42" width="210" height="236" rx="16" fill="#27272e" stroke="#3a3a44"/>
  <circle cx="149" cy="160" r="56" fill="#2f5bff" fill-opacity="0.22"/>
  <circle cx="149" cy="160" r="24" fill="#1f87fc"/>
  <text x="280" y="88" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16" font-weight="500">v2.3 · iPhone 15</text>
  <text x="280" y="130" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="28" font-weight="600">Sync across devices</text>
  <text x="280" y="168" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="17">Pick up your workspace in</text>
  <text x="280" y="194" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="17">seconds on phone and desktop.</text>
  <rect x="280" y="226" width="240" height="46" rx="23" fill="#e4e4e7"/>
  <text x="358" y="255" fill="#0b0b0c" font-family="system-ui, sans-serif" font-size="17" font-weight="600">Continue</text>
</svg>
`);

/** Onboarding hero captured on iPad Air (wider full-bleed tablet layout for compare). */
export const ONBOARDING_LARGE_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="960" height="320" viewBox="0 0 960 320">
  <rect width="960" height="320" fill="#17171a"/>
  <rect x="20" y="18" width="920" height="284" rx="20" fill="#202025" stroke="#36363f" stroke-width="2"/>
  <rect x="44" y="42" width="380" height="236" rx="16" fill="#27272e" stroke="#3c3c46"/>
  <circle cx="234" cy="160" r="68" fill="#1df0d7" fill-opacity="0.16"/>
  <circle cx="234" cy="160" r="28" fill="#1f87fc"/>
  <text x="458" y="88" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="16" font-weight="500">v2.4 · iPad Air layout</text>
  <text x="458" y="132" fill="#ffffff" font-family="system-ui, sans-serif" font-size="32" font-weight="600">Sync across devices</text>
  <text x="458" y="172" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="18">Pick up your workspace in seconds</text>
  <text x="458" y="198" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="18">with offline queue recovery.</text>
  <rect x="458" y="226" width="320" height="48" rx="24" fill="#f4f4f5"/>
  <text x="568" y="256" fill="#0b0b0c" font-family="system-ui, sans-serif" font-size="18" font-weight="600">Get started</text>
</svg>
`);

/** Store screenshot: offline banner capture. */
export const STORE_OFFLINE_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="750" viewBox="0 0 1200 750">
  <rect width="1200" height="750" fill="#141416"/>
  <rect x="120" y="64" width="960" height="622" rx="20" fill="#1c1c1f" stroke="#2e2e34" stroke-width="2"/>
  <rect x="156" y="106" width="888" height="58" rx="12" fill="#2c2419" stroke="#4d3d22"/>
  <circle cx="190" cy="135" r="7" fill="#f5b14c"/>
  <text x="214" y="141" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="18" font-weight="500">Offline mode · 3 changes queued for sync</text>
  <rect x="156" y="196" width="888" height="128" rx="14" fill="#232327"/>
  <rect x="184" y="228" width="280" height="18" rx="6" fill="#3a3a42"/>
  <rect x="184" y="264" width="520" height="14" rx="6" fill="#2f2f36"/>
  <rect x="156" y="346" width="888" height="128" rx="14" fill="#232327"/>
  <rect x="184" y="378" width="220" height="18" rx="6" fill="#3a3a42"/>
  <rect x="184" y="414" width="460" height="14" rx="6" fill="#2f2f36"/>
</svg>
`);

/** Store screenshot: push notification permissions card. */
export const STORE_NOTIFICATIONS_SVG = svgDataUri(`
<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="750" viewBox="0 0 1200 750">
  <rect width="1200" height="750" fill="#141416"/>
  <rect x="280" y="88" width="640" height="574" rx="24" fill="#1c1c1f" stroke="#2e2e34" stroke-width="2"/>
  <text x="332" y="160" fill="#ffffff" font-family="system-ui, sans-serif" font-size="26" font-weight="600">Release alerts</text>
  <text x="332" y="196" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="17">Get notified when a build finishes or needs sign-off.</text>
  <rect x="332" y="242" width="536" height="84" rx="14" fill="#232327"/>
  <text x="360" y="280" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="18" font-weight="500">TestFlight ready</text>
  <text x="360" y="306" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="14">Build 418 uploaded · iOS 18.2</text>
  <rect x="332" y="348" width="536" height="84" rx="14" fill="#232327"/>
  <text x="360" y="386" fill="#f4f4f5" font-family="system-ui, sans-serif" font-size="18" font-weight="500">Crash threshold</text>
  <text x="360" y="412" fill="#a1a1aa" font-family="system-ui, sans-serif" font-size="14">Alert when crash-free rate drops below 99.5%</text>
  <rect x="332" y="542" width="536" height="54" rx="27" fill="#f4f4f5"/>
  <text x="518" y="576" fill="#0b0b0c" font-family="system-ui, sans-serif" font-size="17" font-weight="600">Enable alerts</text>
</svg>
`);

export const REAL_ASSET_SHOTS = {
  desktop: desktopShot,
  files: filesShot,
  tasks: tasksShot,
} as const;
