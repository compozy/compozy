import type { BrowserChromeBarProps } from "../components/browser-chrome-bar";
import { checkout } from "./browser-fixtures";

const noop = () => {};
export const windowChrome: BrowserChromeBarProps = {
  url: checkout,
  desktop: false,
  canUseDesktop: true,
  protectedPage: false,
  remote: false,
  viewer: false,
  locked: false,
  loading: false,
  active: true,
  drawer: false,
  device: false,
  annotating: false,
  devtools: false,
  zoom: 100,
  appearance: "System",
  back: noop,
  forward: noop,
  navigate: noop,
  reload: noop,
  more: noop,
  setZoom: noop,
  setAppearance: noop,
  onClose: noop,
};
