import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useNavigate } from "@tanstack/react-router";
import { History } from "@compozy/ui/icons";

import { Marker } from "@compozy/ui";

/** Where a rotated conversation came from, with the way back to it. */
export function RotatedMarker({ predecessorId }: { predecessorId: string | undefined }) {
  const computerId = useCurrentComputerId();
  const search = isRemoteComputerId(computerId) ? { computer: computerId } : undefined;
  const navigate = useNavigate();
  return (
    <Marker icon={<History aria-hidden="true" className="size-3" />}>
      This conversation continues from an earlier one.{" "}
      {predecessorId ? (
        <a
          className="underline"
          href={`/session/${encodeURIComponent(predecessorId)}${search ? `?${new URLSearchParams(search)}` : ""}`}
          onClick={event => {
            event.preventDefault();
            void navigate({
              to: "/session/$id",
              params: { id: predecessorId },
              ...(search ? { search } : {}),
            });
          }}
        >
          Read it
        </a>
      ) : null}
    </Marker>
  );
}
