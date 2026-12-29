import { FleetLoading } from "@/systems/fleet/skeleton";

/** The body of the map window until its code is here. It has the frame of the map. */
export function SessionMapSkeleton() {
  return (
    <div className="relative min-h-0 min-w-0 flex-1 overflow-hidden">
      <FleetLoading />
    </div>
  );
}
