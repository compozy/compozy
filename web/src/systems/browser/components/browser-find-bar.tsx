import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, Kbd, SearchInput, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ChevronDown, ChevronUp, X } from "@compozy/ui/icons";
import { browserApi } from "../adapters/browser-api";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope } from "../types";

// Bound both traversal and match storage. Return only counts, never page text.
function findExpression(text: string, index: number) {
  return `(() => {
 const needle=${JSON.stringify(text)}.toLowerCase();
 const selection=window.getSelection();
 if(!selection||!document.body||!needle)return "0/0";
 const walker=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT);
 const matches=[];
 let budget=1000000;
 let nodes=20000;
 for(let node=walker.nextNode();node && --nodes>0 && budget>0 && matches.length<1000;node=walker.nextNode()){
 const chunk=node.data.slice(0,budget);
 budget-=chunk.length;
 if(!node.parentElement?.checkVisibility()||node.parentElement.closest("script,style,template"))continue;
 const value=chunk.toLowerCase();
 for(let i=value.indexOf(needle);i>=0&&matches.length<1000;i=value.indexOf(needle,i+needle.length)){
 if(i+needle.length>chunk.length)break;
 const range=new Range();
 range.setStart(node,i);range.setEnd(node,i+needle.length);
 if(range.getClientRects().length)matches.push(range);
 }
 }
 selection.removeAllRanges();
 if(!matches.length)return "0/0";
 const current=((${index}%matches.length)+matches.length)%matches.length;
 const range=matches[current];
 selection.addRange(range);
 range.startContainer.parentElement.scrollIntoView({block:"nearest",inline:"nearest"});
 return (current+1)+"/"+matches.length+(matches.length===1000||!budget||!nodes?"+":"");
 })()`;
}

export function BrowserFindBar({
  scope,
  tabId,
  onClose,
}: {
  scope: BrowserScope;
  tabId: string;
  onClose: () => void;
}) {
  const search = usePageSearch(scope, tabId);
  return <BrowserFindView {...search} onClose={onClose} />;
}

function usePageSearch(scope: BrowserScope, tabId: string) {
  const [text, setText] = useState("");
  const client = useQueryClient();
  const debounce = useRef<number | undefined>(undefined);
  const request = useRef<AbortController | null>(null);
  const { mutate, reset, data, isPending, error } = useMutation({
    mutationFn: async ({ term, index }: { term: string; index: number }) => {
      request.current?.abort();
      request.current = new AbortController();
      const result = await browserApi.evaluate(
        scope,
        tabId,
        { await_promise: false, timeout_ms: 2500, expression: findExpression(term, index) },
        request.current.signal
      );
      if (typeof result.value !== "string" || !/^\d+\/\d+\+?$/.test(result.value))
        throw new Error("Find unavailable.");
      return result.value;
    },
    onSettled: () => void client.invalidateQueries({ queryKey: browserKeys.journal(scope, {}) }),
  });
  useEffect(() => {
    if (!text) return;
    debounce.current = window.setTimeout(() => mutate({ term: text, index: 0 }), 250);
    return () => {
      window.clearTimeout(debounce.current);
      request.current?.abort();
    };
  }, [text, mutate]);
  const move = (delta: number) => {
    if (!text || isPending) return;
    window.clearTimeout(debounce.current);
    mutate({ term: text, index: data ? parseInt(data, 10) - 1 + delta : 0 });
  };
  return {
    text,
    result: error ? "Find unavailable" : data === "0/0" ? "No match" : data,
    busy: isPending,
    onChange: (value: string) => {
      reset();
      setText(value);
    },
    onMove: move,
  };
}

export function BrowserFindView({
  text,
  result,
  busy,
  onChange,
  onMove,
  onClose,
}: {
  text: string;
  result?: string;
  busy?: boolean;
  onChange: (value: string) => void;
  onMove: (delta: number) => void;
  onClose: () => void;
}) {
  const disabled = !text || busy;
  return (
    <div className="absolute top-2 right-3 z-20 flex max-w-full items-center gap-1 rounded-md border border-line bg-popover p-2 shadow-pop">
      <SearchInput
        autoFocus
        aria-label="Find on page"
        value={text}
        onChange={onChange}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Escape") onClose();
          if (event.key === "Enter" && !disabled) onMove(event.shiftKey ? -1 : 1);
        }}
      />
      <span role="status" className="shrink-0 text-meta text-muted-foreground tabular-nums">
        {result}
      </span>
      {[
        {
          label: "Previous match",
          shortcut: "⇧Enter",
          icon: ChevronUp,
          run: () => onMove(-1),
          disabled,
        },
        {
          label: "Next match",
          shortcut: "Enter",
          icon: ChevronDown,
          run: () => onMove(1),
          disabled,
        },
        { label: "Close find bar", shortcut: "Esc", icon: X, run: onClose, disabled: false },
      ].map(({ label, shortcut, icon: Icon, run, disabled: inactive }) => (
        <Tooltip key={label}>
          <TooltipTrigger
            render={
              <Button
                variant="quiet"
                size="icon-sm"
                aria-label={label}
                onClick={run}
                disabled={inactive}
              />
            }
          >
            <Icon />
          </TooltipTrigger>
          <TooltipContent>
            {label}
            <Kbd>{shortcut}</Kbd>
          </TooltipContent>
        </Tooltip>
      ))}
    </div>
  );
}
