import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useNavigate } from "@tanstack/react-router";
import { History } from "@compozy/ui/icons";

import { Marker } from "@compozy/ui";

/** Where a rotated conversation came from, with the way back to it. */
export function RotatedMarker({ predecessorId }: { predecessorId: string | undefined }) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const search = isRemoteComputerId(computerId) ? { computer: computerId } : undefined;
  const navigate = useNavigate();
  return (
    <Marker icon={<History aria-hidden="true" className="size-3" />}>
      {m.session_background_this_conversation_continues_from_an_earlier_one({}, { locale })}{" "}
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
          {m.session_background_read_it({}, { locale })}
        </a>
      ) : null}
    </Marker>
  );
}
