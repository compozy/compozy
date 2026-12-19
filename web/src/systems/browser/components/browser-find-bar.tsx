import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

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
        aria-label={m.browser_find_on_page({}, { locale })}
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
        {find.error
          ? m.browser_find_unavailable({}, { locale })
          : find.data?.value === false
            ? m.browser_no_match({}, { locale })
            : ""}
      </span>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label={m.browser_previous_match({}, { locale })}
        disabled={disabled}
        onClick={() => find.mutate(true)}
      >
        <ChevronUp />
      </Button>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label={m.browser_next_match({}, { locale })}
        disabled={disabled}
        onClick={() => find.mutate(false)}
      >
        <ChevronDown />
      </Button>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label={m.browser_close_find_bar({}, { locale })}
        onClick={onClose}
      >
        <X />
      </Button>
    </div>
  );
}
