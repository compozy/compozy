import { BrowserSiteIcon } from "@/systems/browser/components/browser-site-icon";
import type { SiteId } from "./model";
import { siteIcon } from "./site-icons";

export function SiteIcon({ site }: { site: SiteId }) {
  return <BrowserSiteIcon src={siteIcon(site)} />;
}
