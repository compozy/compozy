import { renderLandingOG } from "@/lib/og/templates/landing";

export const alt = "CompozyOS: the autonomous control plane for your agents";

export const size = {
  width: 1200,
  height: 630,
};

export const contentType = "image/png";
export const dynamic = "force-static";

export default async function Image() {
  return renderLandingOG();
}
