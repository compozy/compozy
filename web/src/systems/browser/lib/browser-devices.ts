import type { BrowserViewport } from "../types";
export const browserDevices = [
  ["Phone", "iphone-se", "iPhone SE", 375, 667, { dpr: 2, mobile: true, touch: true }],
  ["Phone", "iphone-xr", "iPhone XR", 414, 896, { dpr: 2, mobile: true, touch: true }],
  ["Phone", "iphone-12-pro", "iPhone 12 Pro", 390, 844, { dpr: 3, mobile: true, touch: true }],
  [
    "Phone",
    "iphone-14-pro-max",
    "iPhone 14 Pro Max",
    430,
    932,
    { dpr: 3, mobile: true, touch: true },
  ],
  ["Phone", "pixel-7", "Pixel 7", 412, 915, { dpr: 3, mobile: true, touch: true }],
  [
    "Phone",
    "samsung-galaxy-s8-plus",
    "Samsung Galaxy S8+",
    360,
    740,
    { dpr: 3, mobile: true, touch: true },
  ],
  [
    "Phone",
    "samsung-galaxy-s20-ultra",
    "Samsung Galaxy S20 Ultra",
    412,
    915,
    { dpr: 3, mobile: true, touch: true },
  ],
  ["Phone", "galaxy-z-fold-5", "Galaxy Z Fold 5", 344, 882, { dpr: 3, mobile: true, touch: true }],
  [
    "Phone",
    "samsung-galaxy-a51-71",
    "Samsung Galaxy A51/71",
    412,
    914,
    { dpr: 3, mobile: true, touch: true },
  ],
  ["Tablet", "ipad-mini", "iPad Mini", 768, 1024, { dpr: 2, mobile: true, touch: true }],
  ["Tablet", "ipad-air", "iPad Air", 820, 1180, { dpr: 2, mobile: true, touch: true }],
  ["Tablet", "ipad-pro", "iPad Pro", 1024, 1366, { dpr: 2, mobile: true, touch: true }],
  ["Tablet", "surface-pro-7", "Surface Pro 7", 912, 1368, { dpr: 2, mobile: false, touch: true }],
  ["Tablet", "surface-duo", "Surface Duo", 540, 720, { dpr: 2, mobile: true, touch: true }],
  [
    "Tablet",
    "asus-zenbook-fold",
    "Asus Zenbook Fold",
    853,
    1280,
    { dpr: 2, mobile: false, touch: true },
  ],
  ["Desktop", "nest-hub", "Nest Hub", 1024, 600, { dpr: 1, mobile: false, touch: false }],
  ["Desktop", "nest-hub-max", "Nest Hub Max", 1280, 800, { dpr: 1, mobile: false, touch: false }],
] as const;
export const validBrowserSize = ({ width, height }: BrowserViewport) =>
  [width, height].every(n => Number.isInteger(n) && n >= 100 && n <= 4096);
export function resizeBrowserViewport(
  current: BrowserViewport,
  axis: "width" | "height",
  value: number,
  locked: boolean
): BrowserViewport {
  const { width, height } = current;
  const next = { mode: "freeform", width, height, [axis]: value };
  if (locked && validBrowserSize(current)) {
    if (axis === "width") next.height = Math.round((value * height) / width);
    else next.width = Math.round((value * width) / height);
  }
  return next;
}
