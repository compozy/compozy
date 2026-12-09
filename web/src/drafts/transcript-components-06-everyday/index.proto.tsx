/**
 * Screen 06 (`transcript-components-06-everyday`): everyday, calendar, logistics, content,
 * social analytics, local dining, cited research, and decision cards (`visualization-map-v2.md` §5).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useState, type ReactNode } from "react";

import { ComponentBlockView } from "../transcript-components-shared/component-block-view";
import { SendToSessionDialog } from "../transcript-components-shared/send-to-session-dialog";
import {
  AgentTurn,
  TranscriptSessionFrame,
  TranscriptToolRow,
  UserTurn,
  UserTurnWithProvenance,
  WorkingLine,
} from "../transcript-components-shared/session-transcript-frame";
import type { TranscriptAction } from "../transcript-components-shared/types";
import {
  BUFFER_PROVENANCE,
  CHOOSE_PLAN_BLOCK,
  CONTENT_CALENDAR_BLOCK,
  LAUNCH_POST_BLOCK,
  RESEARCH_SOURCES_BLOCK,
  SOCIAL_PERFORMANCE_BLOCK,
} from "./fixtures-content";
import {
  CALENDAR_PROVENANCE,
  CALENDAR_TODAY_BLOCK,
  PACKAGE_TRACKING_BLOCK,
  PLACES_PROVENANCE,
  RESTAURANT_PICKS_BLOCK,
  SHIPPING_PROVENANCE,
  WEATHER_LISBON_BLOCK,
  WEATHER_PROVENANCE,
} from "./fixtures-everyday";

export const meta = definePrototype({
  title: "06 · Everyday & content",
  spec: "transcript-components",
  surface: "S6",
  states: [
    { id: "weather", label: "Lisbon weather" },
    { id: "calendar-today", label: "Calendar today" },
    { id: "package-tracking", label: "Package tracking" },
    { id: "content-calendar", label: "Content calendar (agent fence)" },
    { id: "launch-post", label: "Launch post draft (variants)" },
    { id: "social-performance", label: "Social performance (Buffer)" },
    { id: "restaurant-picks", label: "Chiado dinner gallery" },
    { id: "research-sources", label: "EU AI Act research + sources" },
    { id: "choose-plan", label: "Choose hosting plan" },
  ],
});

function EverydayFrame({
  sessionTitle,
  prompt,
  toolRow,
  card,
  agentReply,
  pendingPrompt,
  sentPrompt,
  onCancelPrompt,
  onConfirmPrompt,
}: {
  sessionTitle: string;
  prompt: string;
  toolRow?: { name: string; arg: string; duration: string; payload: string };
  card: ReactNode;
  agentReply: string;
  pendingPrompt?: { sourceTitle: string; message: string } | null;
  sentPrompt?: { sourceTitle: string; message: string } | null;
  onCancelPrompt?: () => void;
  onConfirmPrompt?: (message: string) => void;
}) {
  return (
    <TranscriptSessionFrame
      isRunning={Boolean(sentPrompt)}
      overlay={
        pendingPrompt && onCancelPrompt && onConfirmPrompt ? (
          <SendToSessionDialog
            message={pendingPrompt.message}
            onCancel={onCancelPrompt}
            onConfirm={onConfirmPrompt}
            sourceTitle={pendingPrompt.sourceTitle}
          />
        ) : undefined
      }
      prFacts={null}
      project="personal"
      secondTabTitle="Lisbon week notes"
      title={sessionTitle}
    >
      <UserTurn>{prompt}</UserTurn>
      <div className="flex flex-col gap-3">
        {toolRow ? (
          <TranscriptToolRow
            arg={toolRow.arg}
            duration={toolRow.duration}
            name={toolRow.name}
            payload={toolRow.payload}
          />
        ) : null}
        {card}
        <AgentTurn>{agentReply}</AgentTurn>
      </div>
      {sentPrompt ? (
        <div className="flex flex-col gap-4">
          <UserTurnWithProvenance source={sentPrompt.sourceTitle}>
            {sentPrompt.message}
          </UserTurnWithProvenance>
          <WorkingLine who="Claude" />
        </div>
      ) : null}
    </TranscriptSessionFrame>
  );
}

export default function EverydayPrototype({ state }: PrototypeProps) {
  return <EverydayPrototypeBody key={state} state={state} />;
}

function EverydayPrototypeBody({ state }: PrototypeProps) {
  const [pendingPrompt, setPendingPrompt] = useState<{
    sourceTitle: string;
    message: string;
  } | null>(null);
  const [sentPrompt, setSentPrompt] = useState<{
    sourceTitle: string;
    message: string;
  } | null>(null);

  const handlePromptAction = (sourceTitle: string) => (action: TranscriptAction) => {
    if (action.kind !== "prompt_session" || !action.content) return false;
    setPendingPrompt({ sourceTitle, message: action.content });
    return true;
  };

  const confirmPrompt = (message: string) => {
    if (!pendingPrompt) return;
    setSentPrompt({ sourceTitle: pendingPrompt.sourceTitle, message });
    setPendingPrompt(null);
  };

  switch (state) {
    case "calendar-today":
      return (
        <EverydayFrame
          agentReply="You have a two-hour open block right after the pipeline review before your 1:1 with Priya."
          card={
            <ComponentBlockView
              block={CALENDAR_TODAY_BLOCK}
              provenance={CALENDAR_PROVENANCE}
            />
          }
          prompt="What's on my calendar today?"
          sessionTitle="Daily briefing"
          toolRow={{
            name: "calendar.list_events",
            arg: "date:2026-12-09 tz:Europe/Lisbon",
            duration: "112 ms",
            payload: JSON.stringify(
              {
                date: "2026-12-09",
                timezone: "Europe/Lisbon",
                events: 4,
                total_minutes: 150,
              },
              null,
              2
            ),
          }}
        />
      );

    case "package-tracking":
      return (
        <EverydayFrame
          agentReply="It left the Prior Velho depot this morning and needs a signature at reception when the courier arrives this afternoon."
          card={
            <ComponentBlockView
              block={PACKAGE_TRACKING_BLOCK}
              provenance={SHIPPING_PROVENANCE}
            />
          }
          prompt="Where is my package?"
          sessionTitle="Deliveries"
          toolRow={{
            name: "shipping.track",
            arg: "carrier:dhl tracking:JD0146000094821",
            duration: "178 ms",
            payload: JSON.stringify(
              {
                carrier: "DHL Express",
                tracking: "JD0146000094821",
                status: "out_for_delivery",
                eta: "2026-12-09T16:00:00Z/2026-12-09T18:00:00Z",
              },
              null,
              2
            ),
          }}
        />
      );

    case "content-calendar":
      return (
        <EverydayFrame
          agentReply="Spaced the long-form engineering essay between two shorter social drops so each channel reinforces Tuesday's post."
          card={
            <ComponentBlockView
              block={CONTENT_CALENDAR_BLOCK}
              onAction={handlePromptAction("Content schedule")}
            />
          }
          onCancelPrompt={() => setPendingPrompt(null)}
          onConfirmPrompt={confirmPrompt}
          pendingPrompt={pendingPrompt}
          prompt="Plan next week's posts"
          sentPrompt={sentPrompt}
          sessionTitle="Next week's content"
        />
      );

    case "launch-post":
      return (
        <EverydayFrame
          agentReply="Switch between the LinkedIn version and the X thread inside the card — Copy and Send both follow the active variant."
          card={
            <ComponentBlockView
              block={LAUNCH_POST_BLOCK}
              onAction={handlePromptAction("Launch post draft")}
            />
          }
          onCancelPrompt={() => setPendingPrompt(null)}
          onConfirmPrompt={confirmPrompt}
          pendingPrompt={pendingPrompt}
          prompt="Draft the launch post for LinkedIn and X"
          sentPrompt={sentPrompt}
          sessionTitle="Release launch copy"
        />
      );

    case "social-performance":
      return (
        <EverydayFrame
          agentReply="The short workspace clip outperformed text posts by more than two-to-one on both impressions and clicks."
          card={
            <ComponentBlockView
              block={SOCIAL_PERFORMANCE_BLOCK}
              provenance={BUFFER_PROVENANCE}
            />
          }
          prompt="How did last week's posts perform?"
          sessionTitle="Weekly social review"
          toolRow={{
            name: "buffer.analytics",
            arg: "window:2026-12-01..2026-12-07 channels:all",
            duration: "165 ms",
            payload: JSON.stringify(
              {
                window: "2026-12-01..2026-12-07",
                impressions: 46800,
                previous_impressions: 37740,
                clicks: 612,
                posts: 3,
              },
              null,
              2
            ),
          }}
        />
      );

    case "restaurant-picks":
      return (
        <EverydayFrame
          agentReply="Cantinho and Prado both still have tables around 20:00; Taberna is walk-in only so arrive early if you pick it."
          card={
            <ComponentBlockView
              block={RESTAURANT_PICKS_BLOCK}
              provenance={PLACES_PROVENANCE}
            />
          }
          prompt="Find dinner for 4 near Chiado tonight"
          sessionTitle="Dinner in Lisbon"
          toolRow={{
            name: "places.search",
            arg: 'query:"dinner" near:"Chiado, Lisbon" party:4 date:2026-12-09',
            duration: "230 ms",
            payload: JSON.stringify(
              {
                area: "Chiado, Lisbon",
                party_size: 4,
                date: "2026-12-09",
                matches: 4,
              },
              null,
              2
            ),
          }}
        />
      );

    case "research-sources":
      return (
        <EverydayFrame
          agentReply="Click any numbered citation or source chip to inspect the exact passage — the Annex XI summary rule is the main near-term item for model providers."
          card={<ComponentBlockView block={RESEARCH_SOURCES_BLOCK} />}
          prompt="Summarize what changed in the EU AI Act this month"
          sessionTitle="EU AI Act briefing"
        />
      );

    case "choose-plan":
      return (
        <EverydayFrame
          agentReply="Growth fits your current seat count and API volume with comfortable headroom — picking an option asks you to confirm before sending."
          card={
            <ComponentBlockView
              block={CHOOSE_PLAN_BLOCK}
              onAction={handlePromptAction("Hosting tier comparison")}
            />
          }
          onCancelPrompt={() => setPendingPrompt(null)}
          onConfirmPrompt={confirmPrompt}
          pendingPrompt={pendingPrompt}
          prompt="Which plan should we pick?"
          sentPrompt={sentPrompt}
          sessionTitle="Infrastructure procurement"
        />
      );

    default:
      return (
        <EverydayFrame
          agentReply="Mild afternoon with a cooler drop after sunset — a light jacket is plenty if you are heading out tonight."
          card={
            <ComponentBlockView
              block={WEATHER_LISBON_BLOCK}
              provenance={WEATHER_PROVENANCE}
            />
          }
          prompt="What's the temperature in Lisbon?"
          sessionTitle="Lisbon weather"
          toolRow={{
            name: "weather.forecast",
            arg: 'location:"Lisbon, PT" units:metric',
            duration: "95 ms",
            payload: JSON.stringify(
              {
                location: "Lisbon, PT",
                temp_c: 21,
                feels_like_c: 20,
                condition: "Sunny",
                humidity_pct: 52,
              },
              null,
              2
            ),
          }}
        />
      );
  }
}
