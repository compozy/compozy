import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, SearchInput } from "@compozy/ui";
import { ChevronDown, ChevronUp, X } from "@compozy/ui/icons";
import { browserApi } from "../adapters/browser-api";
import { browserKeys } from "../lib/query-keys";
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
  const client = useQueryClient();
  const find = useMutation({
    mutationFn: (backwards: boolean) =>
      browserApi.evaluate(scope, tabId, {
        await_promise: false,
        timeout_ms: 2500,
        expression:
          "window.find(" +
          JSON.stringify(text) +
          ",false," +
          String(backwards) +
          ",true,false,true,false)",
      }),
    // The browser records both successful and failed evaluations in the journal.
    onSettled: () => {
      void client.invalidateQueries({ queryKey: browserKeys.journal(scope, {}) });
    },
  });
  const disabled = !text || find.isPending;
  return (
    <div className="absolute top-2 right-3 z-20 flex max-w-full items-center gap-1 rounded-md border border-line bg-popover p-2 shadow-pop">
      <SearchInput
        aria-label="Find on page"
        autoFocus
        value={text}
        onChange={value => {
          setText(value);
          find.reset();
        }}
        onKeyDown={event => {
          if (event.key === "Escape") onClose();
          if (event.key === "Enter" && !disabled) find.mutate(event.shiftKey);
        }}
      />
      <span role="status" className="text-meta text-muted-foreground">
        {find.error ? "Find unavailable" : find.data?.value === false ? "No match" : ""}
      </span>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label="Previous match"
        disabled={disabled}
        onClick={() => find.mutate(true)}
      >
        <ChevronUp />
      </Button>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label="Next match"
        disabled={disabled}
        onClick={() => find.mutate(false)}
      >
        <ChevronDown />
      </Button>
      <Button variant="quiet" size="icon-sm" aria-label="Close find bar" onClick={onClose}>
        <X />
      </Button>
    </div>
  );
}
