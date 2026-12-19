import { useEffect, useRef, useState } from "react";
import { Button, SearchInput } from "@compozy/ui";
import { ChevronDown, ChevronUp, X } from "@compozy/ui/icons";
export function FindBar({
  query,
  onChange,
  close,
}: {
  query: string;
  onChange: (value: string) => void;
  close: () => void;
}) {
  const [match, setMatch] = useState(0);
  const host = useRef<HTMLDivElement>(null);
  const [count, setCount] = useState(0);
  useEffect(() => {
    const content = host.current?.parentElement?.querySelector("[data-browser-page]");
    if (!content) return;
    const selection = window.getSelection();
    const matches: Range[] = [];
    const needle = query.toLowerCase();
    if (needle) {
      const walker = document.createTreeWalker(content, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const text = node.textContent?.toLowerCase() ?? "";
        for (let i = text.indexOf(needle); i >= 0; i = text.indexOf(needle, i + needle.length)) {
          const range = document.createRange();
          range.setStart(node, i);
          range.setEnd(node, i + needle.length);
          matches.push(range);
        }
      }
    }
    setCount(matches.length);
    const current = matches[match];
    if (!current || !selection) return;
    selection.removeAllRanges();
    selection.addRange(current);
    current.startContainer.parentElement?.scrollIntoView({ block: "nearest" });
    return () => {
      if (selection.rangeCount && selection.getRangeAt(0) === current) selection.removeAllRanges();
    };
  }, [query, match]);
  const move = (delta: number) => count && setMatch((match + delta + count) % count);
  return (
    <div
      ref={host}
      className="absolute top-2 right-3 flex max-w-full items-center gap-1 rounded-md border border-line bg-popover p-2 shadow-pop"
    >
      <SearchInput
        autoFocus
        aria-label="Find on page"
        value={query}
        onChange={next => {
          setMatch(0);
          onChange(next);
        }}
        onKeyDown={event => {
          if (event.key === "Enter") move(event.shiftKey ? -1 : 1);
          if (event.key === "Escape") close();
        }}
      />
      <span className="mx-2 text-meta text-muted-foreground tabular-nums">
        {count ? match + 1 : 0}/{count}
      </span>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label="Previous match"
        disabled={!count}
        onClick={() => move(-1)}
      >
        <ChevronUp />
      </Button>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label="Next match"
        disabled={!count}
        onClick={() => move(1)}
      >
        <ChevronDown />
      </Button>
      <Button variant="quiet" size="icon-sm" aria-label="Close find" onClick={close}>
        <X />
      </Button>
    </div>
  );
}
