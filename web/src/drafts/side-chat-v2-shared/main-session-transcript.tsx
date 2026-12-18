import { MessagesSquare } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import { Button, Markdown, StateGlyph, TypingDots } from "@compozy/ui";

import { MAIN_TRANSCRIPT_TURNS } from "./fixtures";
import type { MainTranscriptTurn } from "./types";

function AskSelectionToolbar({
  excerpt,
  onAsk,
  sticky = false,
}: {
  excerpt: string;
  onAsk: (text: string) => void;
  sticky?: boolean;
}) {
  return (
    <div
      className={
        sticky
          ? "sticky bottom-3 self-start rounded-md border border-line bg-popover px-1.5 py-1 shadow-pop"
          : "mb-2 inline-flex items-center gap-1 rounded-md border border-line bg-popover px-1.5 py-1 shadow-pop"
      }
      data-testid="main-selection-ask-toolbar"
      role="toolbar"
    >
      <Button
        data-testid="ask-in-side-chat-button"
        onClick={() => onAsk(excerpt)}
        size="xs"
        type="button"
        variant="quiet"
      >
        <MessagesSquare aria-hidden="true" data-icon="inline-start" />
        Ask in side chat
      </Button>
    </div>
  );
}

function HighlightedSelectionTurn({
  turn,
  activeExcerpt,
  onAsk,
}: {
  turn: MainTranscriptTurn;
  activeExcerpt: string | null;
  onAsk: (text: string) => void;
}) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-transcript-message text-fg">
        I&apos;ve staged the Goose migration and updated the repository layer. Before flipping the
        dual-read flag, note two subtle invariants:
      </p>
      <div className="relative">
        {activeExcerpt ? <AskSelectionToolbar excerpt={activeExcerpt} onAsk={onAsk} /> : null}
        <p className="rounded-xs bg-accent/18 px-1.5 py-1 text-transcript-message text-fg">
          1. {turn.selectableExcerpt}
        </p>
      </div>
      <p className="text-transcript-message text-fg">
        2. Adding <code className="font-mono text-small-body">(invoice_id, created_at DESC)</code>{" "}
        avoids the temp B-tree sort during backfill, keeping p99 reads under 4 ms while WAL
        checkpoints run concurrently.
      </p>
    </div>
  );
}

function MainTranscriptRow({
  turn,
  showSelectionToolbar,
  activeExcerpt,
  onAsk,
}: {
  turn: MainTranscriptTurn;
  showSelectionToolbar: boolean;
  activeExcerpt: string | null;
  onAsk: (text: string) => void;
}) {
  if (turn.role === "user") {
    return (
      <div className="flex w-full justify-end">
        <div className="max-w-[85%] rounded-lg bg-surface-2 px-4 py-3 text-body leading-relaxed text-fg">
          {turn.text}
        </div>
      </div>
    );
  }
  if (turn.selectableExcerpt && showSelectionToolbar) {
    return <HighlightedSelectionTurn activeExcerpt={activeExcerpt} onAsk={onAsk} turn={turn} />;
  }
  return (
    <Markdown className="text-transcript-message text-fg" compact="relaxed">
      {turn.text}
    </Markdown>
  );
}

export function MainSessionTranscript({
  mainWorking,
  mainReadOnly,
  viewer,
  showSelectionToolbar,
  onAskInSideChat,
}: {
  mainWorking: boolean;
  mainReadOnly: boolean;
  viewer: boolean;
  showSelectionToolbar: boolean;
  onAskInSideChat: (excerpt: string) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [selectedMainText, setSelectedMainText] = useState<string | null>(null);

  useEffect(() => {
    if (mainReadOnly || viewer) return;
    const onSelectionChange = () => {
      const container = containerRef.current;
      const sel = window.getSelection();
      if (!container || !sel || sel.isCollapsed) {
        setSelectedMainText(null);
        return;
      }
      const anchor = sel.anchorNode;
      if (!anchor || !container.contains(anchor)) return;
      const text = sel.toString().trim();
      setSelectedMainText(text.length > 0 ? text : null);
    };
    document.addEventListener("selectionchange", onSelectionChange);
    return () => document.removeEventListener("selectionchange", onSelectionChange);
  }, [mainReadOnly, viewer]);

  const handleAsk = (excerpt: string) => {
    onAskInSideChat(excerpt);
    setSelectedMainText(null);
  };

  const activeExcerpt =
    selectedMainText ??
    (showSelectionToolbar ? (MAIN_TRANSCRIPT_TURNS[1]?.selectableExcerpt ?? null) : null);

  return (
    <div
      className="relative flex min-h-0 flex-1 flex-col overflow-y-auto"
      data-testid="main-session-transcript"
      ref={containerRef}
    >
      <div className="mx-auto flex w-full max-w-2xl flex-col gap-5 px-6 py-6">
        {MAIN_TRANSCRIPT_TURNS.map(turn => (
          <MainTranscriptRow
            activeExcerpt={activeExcerpt}
            key={turn.id}
            onAsk={handleAsk}
            showSelectionToolbar={showSelectionToolbar}
            turn={turn}
          />
        ))}

        {selectedMainText && !showSelectionToolbar ? (
          <AskSelectionToolbar excerpt={selectedMainText} onAsk={handleAsk} sticky />
        ) : null}

        {mainWorking ? (
          <p
            className="flex items-center gap-2 text-small-body text-muted-foreground"
            role="status"
          >
            <StateGlyph size="sm" state="running" />
            General is working
            <TypingDots />
          </p>
        ) : null}
      </div>
    </div>
  );
}
