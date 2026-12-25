import { useEffect, useRef, useState } from "react";
import { BrowserFindView } from "@/systems/browser/components/browser-find-view";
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
    <div ref={host}>
      <BrowserFindView
        text={query}
        onChange={next => {
          setMatch(0);
          onChange(next);
        }}
        onClose={close}
        result={count ? match + 1 + "/" + count : "No match"}
        onMove={move}
      />
    </div>
  );
}
