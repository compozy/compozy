import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { Activity } from "@compozy/ui/icons";
import { use, useMemo } from "react";

import { MessageMarkdown } from "@/systems/session/components/message-markdown";
import { hasOpenUIFence } from "@/systems/session/lib/session-openui";
import {
  SessionOpenUIActionScope,
  SessionOpenUIMessageContext,
  useSessionOpenUIHost,
} from "@/systems/session";
import { Marker, MarkerMeta, type OpenUIFenceHost, type StreamMarkdownSlots } from "@compozy/ui";

export function SessionMessageText({
  text,
  streaming = false,
  reveal = false,
  slots,
  authored = false,
  openUI,
}: {
  text: string;
  streaming?: boolean;
  /** Assistant prose: smooth reveal while streaming (ADR-008). */
  reveal?: boolean;
  /** Inline nodes `text` places with `composeMarkdownSlots`. */
  slots?: StreamMarkdownSlots;
  /** Operator-typed prose (user turns): authored line breaks and safe links. */
  authored?: boolean;
  /** Renders `openui` fences of assistant prose as component blocks. */
  openUI?: OpenUIFenceHost;
}) {
  return (
    <MessageMarkdown
      content={text}
      streaming={streaming}
      reveal={reveal}
      slots={slots}
      authored={authored}
      openPaths={!authored}
      openUI={openUI}
    />
  );
}

interface SessionAnswerTextProps {
  /** The first timeline part of the row: it locates the row's `openui` fences in the message. */
  partId: string;
  text: string;
  streaming: boolean;
}

function SessionOpenUIAnswerText({ partId, text, streaming }: SessionAnswerTextProps) {
  const host = useSessionOpenUIHost(partId, text);
  const openUI = useMemo(
    () => (host ? { ...host, ActionScope: SessionOpenUIActionScope } : undefined),
    [host]
  );
  return <SessionMessageText text={text} streaming={streaming} reveal openUI={openUI} />;
}

/**
 * Assistant prose with a smooth reveal. Inside a session transcript, its `openui` fences render
 * as component blocks.
 */
export function SessionAnswerText(props: SessionAnswerTextProps) {
  const message = use(SessionOpenUIMessageContext);
  if (message && hasOpenUIFence(props.text)) return <SessionOpenUIAnswerText {...props} />;
  return <SessionMessageText text={props.text} streaming={props.streaming} reveal />;
}

/**
 * Unrecognized data event as a one-line marker: the raw event name is the mono
 * meta — never a pill, never a payload-preview card. The full payload stays
 * inspectable through the session inspector, not the transcript.
 */
export function SessionDataEventMarker({ name }: { name: string }) {
  const locale = useLocale();

  return (
    <Marker data-testid="session-data-part" icon={<Activity />}>
      <b>{m.web_chat_data_event({}, { locale })}</b> <MarkerMeta>{name}</MarkerMeta>
    </Marker>
  );
}
