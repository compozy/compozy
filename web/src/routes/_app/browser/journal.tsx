import { createFileRoute } from "@tanstack/react-router";

import { createOsRouteSync } from "@/systems/os";

export const Route = createFileRoute("/_app/browser/journal")({
  component: createOsRouteSync("browser"),
});
