import { useEffect, useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import {
  Button,
  Kbd,
  SearchInput,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  toast,
} from "@compozy/ui";
import { ChevronDown, ChevronUp, X } from "@compozy/ui/icons";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope } from "../types";

export function BrowserFindBar({
  scope,
  tabId,
  onClose,
}: {
  scope: BrowserScope;
  tabId: string;
  onClose: () => void;
}) {
  const [text, setText] = useState("");
  const debounce = useRef<number | undefined>(undefined);
  const request = useRef<AbortController | null>(null);
  const { workspaceId, computerId, profile } = scope;
  const searching = Boolean(text.trim());
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- Find only moves a page highlight. It does not change a tab snapshot or journal row.
  const { mutate, reset, data, isPending, error } = useMutation({
    mutationFn: ({ query, direction }: { query: string; direction: "forward" | "backward" }) => {
      request.current?.abort();
      request.current = new AbortController();
      return browserApi.find(scope, tabId, { query, direction }, request.current.signal);
    },
  });
  useEffect(() => {
    if (!searching) return;
    return () => {
      if (!request.current) return;
      request.current.abort();
      request.current = null;
      void browserApi
        .find({ workspaceId, computerId, profile }, tabId, { direction: "close" })
        .catch(() => toast.error("Could not clear the search highlight."));
    };
  }, [searching, workspaceId, computerId, profile, tabId]);
  useEffect(() => {
    if (!searching) return;
    debounce.current = window.setTimeout(() => mutate({ query: text, direction: "forward" }), 250);
    return () => {
      window.clearTimeout(debounce.current);
      request.current?.abort();
    };
  }, [text, searching, mutate]);
  const move = (delta: number) => {
    if (!searching || isPending) return;
    window.clearTimeout(debounce.current);
    mutate({ query: text, direction: delta < 0 ? "backward" : "forward" });
  };
  const result =
    data &&
    (data.count === 0 && !data.truncated
      ? "No match"
      : data.active_index + "/" + data.count + (data.truncated ? "+" : ""));
  return (
    <BrowserFindView
      text={text}
      result={error ? "Find unavailable" : result}
      busy={isPending}
      onChange={value => {
        reset();
        setText(value);
      }}
      onMove={move}
      onClose={onClose}
    />
  );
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
  const disabled = !text.trim() || busy;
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
