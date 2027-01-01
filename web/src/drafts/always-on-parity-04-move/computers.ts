/** The computers of the account, seen from the one where the Assistant runs. */
import type {
  SessionMoveComputer,
  SessionMoveTargetRow,
} from "@/systems/session/lib/session-move-view";

import type { MoveCopy } from "./copy";

export const HERE: SessionMoveComputer = {
  name: "MacBook Pro",
  platform: "darwin_arm64",
  iconKind: "macbook",
};

const ready = (
  name: string,
  platform: SessionMoveComputer["platform"],
  iconKind: SessionMoveComputer["iconKind"],
  projectPath: string | null
): SessionMoveTargetRow => ({
  computerId: name,
  name,
  platform,
  iconKind,
  status: "connected",
  projectPath,
  refusal: null,
});

export const STUDIO = "studio";

export function targetsOf(refusals: MoveCopy["refusals"]): readonly SessionMoveTargetRow[] {
  return [
    ready(STUDIO, "darwin_arm64", "desktop", "~/Code/storefront"),
    ready("devbox", "linux_x86_64", "server", "/srv/code/storefront"),
    ready("build-eu-frankfurt-02", "linux_arm64", "server", "/srv/work/clients/storefront"),
    ready("mac-mini-lab", "darwin_arm64", "desktop", "~/Code/storefront"),
    {
      ...ready("workstation", "linux_x86_64", "desktop", "/srv/storefront"),
      status: "offline",
      refusal: refusals.offline,
    },
    {
      ...ready("gpu-vm", "linux_x86_64", "server", "/srv/storefront"),
      refusal: refusals.version,
    },
    {
      ...ready("old-nuc", "linux_x86_64", "desktop", "/srv/storefront"),
      status: "offline",
      refusal: refusals.off,
    },
  ];
}
