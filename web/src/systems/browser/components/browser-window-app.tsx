import type { BrowserWindowAppProps } from "../types";
import { BrowserStartView } from "./browser-start-view";
import { BrowserWindowSkeleton } from "./browser-window-skeleton";
export function BrowserWindowApp(props: BrowserWindowAppProps) {
  if (props.mode === "start") return <BrowserStartView {...props} />;
  return <BrowserWindowSkeleton />;
}
