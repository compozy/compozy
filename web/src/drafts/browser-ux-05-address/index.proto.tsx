import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useEffect, useState } from "react";
import { Button } from "@compozy/ui";
import { BrowserScene } from "../browser-ux-shared/browser-scene";
import { useBrowser } from "../browser-ux-shared/hooks/use-browser";
import { BACKGROUND, hostOf, type Page } from "../browser-ux-shared/model";
import { BlockedPopups, FieldPanel, Suggestions, type Suggestion } from "./address-panel";
import { useFieldBox } from "./hooks/use-field-box";

export const meta = definePrototype({
  title: "Address bar",
  spec: "browser-ux",
  surface: "S5",
  route: "/browser/$tabId",
  roles: ["operator"],
  states: [
    { id: "suggestions", label: "Open tabs, dev servers and visits" },
    { id: "local", label: "A local address without http" },
    { id: "search", label: "No match · Search" },
    { id: "invalid", label: "The address is not valid" },
    { id: "popup", label: "One pop-up blocked" },
    { id: "popups", label: "Many pop-ups blocked" },
  ],
});

const TYPED: Record<string, string> = {
  suggestions: "pay",
  local: "mybox:3000",
  search: "node.js",
  invalid: "http://local host:5173",
};

const POPUPS: Record<string, readonly string[]> = {
  popup: ["https://docs.stripe.com/payments/checkout"],
  popups: [
    "https://docs.stripe.com/payments/checkout",
    "https://docs.stripe.com/testing",
    "http://localhost:5173/receipt/4102",
  ],
};

const PLACES: readonly Suggestion[] = [
  {
    id: "server",
    kind: "server",
    title: "payments-api",
    detail: "localhost:8080 · Dev server",
    url: "http://localhost:8080",
  },
  {
    id: "visit-1",
    kind: "visit",
    title: "Payment Intents API · Stripe Docs",
    detail: "docs.stripe.com",
    url: "https://docs.stripe.com/api/payment_intents",
  },
  {
    id: "visit-2",
    kind: "visit",
    title: "Test payments · Stripe Docs",
    detail: "docs.stripe.com",
    url: "https://docs.stripe.com/testing",
  },
];

const LOCAL = /^(localhost|[\w-]+(\.local)?|\d{1,3}(\.\d{1,3}){3})(:\d+)(\/\S*)?$|^\S+\.local\b/;

function suggestionsFor(text: string, pages: readonly Page[]): Suggestion[] {
  const term = text.trim().toLowerCase();
  if (!term) return [];
  const local = LOCAL.test(term);
  const direct: Suggestion = local
    ? { id: "open", kind: "open", title: `http://${term}`, detail: "Open", url: `http://${term}` }
    : { id: "search", kind: "search", title: term, detail: "Search DuckDuckGo", url: "" };
  const has = (value: string) => value.toLowerCase().includes(term);
  const tabs = pages.flatMap((page): Suggestion[] =>
    has(page.title) || has(page.url)
      ? [
          {
            id: page.id,
            kind: "tab",
            title: page.title,
            detail: hostOf(page.url),
            page,
            url: page.url,
          },
        ]
      : []
  );
  const places = PLACES.filter(item => has(item.title) || has(item.url));
  return local ? [direct, ...tabs, ...places] : [...tabs, ...places, direct];
}

const isInvalid = (text: string) => /^https?:\/\/\S*\s/.test(text.trim());

function Address({ state }: { state: string }) {
  const browser = useBrowser(BACKGROUND);
  const [input, setInput] = useState<HTMLInputElement | null>(null);
  const [text, setText] = useState(TYPED[state] ?? "");
  const [open, setOpen] = useState(state in TYPED && state !== "invalid");
  const [rejected, setRejected] = useState(state === "invalid" ? TYPED.invalid! : "");
  const [highlighted, setHighlighted] = useState(0);
  const [popups, setPopups] = useState(POPUPS[state] ?? []);
  const field = input?.closest<HTMLElement>("[data-slot=input-group]") ?? null;
  const box = useFieldBox(field);
  const items = open
    ? suggestionsFor(
        text,
        browser.order.filter(page => page.id !== browser.activeId)
      )
    : [];
  const shown = rejected || (open ? text : "");

  function choose(item: Suggestion) {
    setOpen(false);
    setRejected("");
    input?.blur();
    if (item.kind === "tab") browser.select(item.id);
    else if (item.url) browser.open({ title: item.title, url: item.url, site: "store" });
  }

  function navigate(value: string) {
    const item = items[highlighted];
    if (isInvalid(value)) {
      setRejected(value);
      setOpen(false);
    } else if (item) choose(item);
  }

  useEffect(() => {
    if (!input) return;
    // On the document: React must handle the event of its controlled field first.
    const onInput = (event: Event) => {
      if (event.target !== input) return;
      setText(input.value);
      setRejected("");
      setHighlighted(0);
      setOpen(true);
    };
    const onBlur = () => setOpen(false);
    const onKeyDown = (event: KeyboardEvent) => {
      const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
      if (step && items.length > 0) {
        event.preventDefault();
        setHighlighted((highlighted + step + items.length) % items.length);
      }
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("input", onInput);
    input.addEventListener("blur", onBlur);
    input.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("input", onInput);
      input.removeEventListener("blur", onBlur);
      input.removeEventListener("keydown", onKeyDown);
    };
  }, [input, items.length, highlighted]);

  useEffect(() => {
    if (!input) return;
    input.setAttribute("aria-invalid", String(Boolean(rejected)));
    input.setAttribute("aria-expanded", String(items.length > 0));
  }, [input, rejected, items.length]);

  return (
    <>
      <BrowserScene
        browser={browser}
        toolbarProps={{ addressRef: setInput, navigate, ...(shown && { url: shown }) }}
        notices={
          rejected ? (
            <FieldPanel box={box} fit>
              <div className="flex items-center gap-3 py-0.5 pr-0.5 pl-2.5 text-small-body">
                <p role="alert" className="min-w-0 flex-1 text-destructive">
                  This address has a space in the host name.
                </p>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setRejected("");
                    input?.focus();
                  }}
                >
                  Edit
                </Button>
              </div>
            </FieldPanel>
          ) : items.length > 0 ? (
            <FieldPanel box={box}>
              <Suggestions
                items={items}
                highlighted={highlighted}
                onHighlight={setHighlighted}
                onChoose={choose}
              />
            </FieldPanel>
          ) : null
        }
      />
      <BlockedPopups
        field={field}
        urls={popups}
        defaultOpen={state === "popups"}
        onOpen={url => {
          setPopups(popups.filter(item => item !== url));
          browser.open({ title: hostOf(url), url, site: "stripe" });
        }}
      />
    </>
  );
}

export default function Prototype({ state }: PrototypeProps) {
  return <Address key={state} state={state} />;
}
