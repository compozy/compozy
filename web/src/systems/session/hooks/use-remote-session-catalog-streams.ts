import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";

import type {
  SessionCatalogEventSourceFactory,
  SessionMessageHandler,
} from "../lib/session-catalog-stream-events";
import { isRemoteSessionScopeDenied } from "../lib/session-list-computer-filter";
import {
  createRemoteSessionCatalogStreams,
  openRemoteSessionCatalogStream,
} from "./remote-session-catalog-stream";

/**
 * Keeps one catalog stream for each linked computer that is connected, enabled and readable. The
 * app shell mounts it one time, so a window neither opens nor closes a stream.
 */
export function useRemoteSessionCatalogStreams({
  enabled,
  eventSourceFactory,
  onSessionMessage,
}: {
  enabled: boolean;
  eventSourceFactory: SessionCatalogEventSourceFactory;
  onSessionMessage?: SessionMessageHandler;
}): void {
  const queryClient = useQueryClient();
  const { canRead, enabledComputers } = useComputers({ enabled, passive: true });
  const readable = canRead
    ? enabledComputers.filter(
        computer => computer.status === "connected" && !isRemoteSessionScopeDenied(computer)
      )
    : [];
  // By value: the registry reads again on each route or load change of a computer.
  const signature = JSON.stringify(readable.map(computer => computer.id).sort());

  const messageRef = useRef(onSessionMessage);
  useEffect(() => {
    messageRef.current = onSessionMessage;
  });

  const streamsRef = useRef<ReturnType<typeof createRemoteSessionCatalogStreams> | null>(null);
  useEffect(() => {
    const streams = createRemoteSessionCatalogStreams(computerId =>
      openRemoteSessionCatalogStream(
        queryClient,
        computerId,
        eventSourceFactory,
        (message, receiver) => messageRef.current?.(message, receiver)
      )
    );
    streamsRef.current = streams;
    return () => {
      streamsRef.current = null;
      streams.close();
    };
  }, [eventSourceFactory, queryClient]);
  // Runs after the effect above, so a new factory or client opens every stream again.
  useEffect(() => {
    streamsRef.current?.sync(JSON.parse(signature) as ComputerId[]);
  }, [eventSourceFactory, queryClient, signature]);
}
