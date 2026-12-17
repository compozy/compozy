"use client";

import { Tabs, TabsContent, TabsList, TabsTrigger, cn } from "@compozy/ui";
import { List, ListFilter, SquareKanban, Tag } from "@compozy/ui/icons";
import Image from "next/image";
import { useState } from "react";

import { ASSET } from "@/components/landing/assets";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { Entrance, Reveal, ScrollWords } from "@/components/site/motion";
import { H2, LandingEyebrow, Lead, Plate, ProductWindow } from "@/components/site/primitives";

const VIEWS = [
  {
    id: "label",
    title: "List",
    icon: List,
    copy: "Label a session by priority and area. Its child sessions inherit both.",
  },
  {
    id: "filter",
    title: "Filter",
    icon: ListFilter,
    copy: "Filter by Urgent to see just the sign-in fix and the payment retry.",
  },
  {
    id: "kanban",
    title: "Kanban",
    icon: SquareKanban,
    copy: "Turn labels into columns. Moving a card changes only its priority.",
  },
] as const;

// Keep the small label text sharp. Each lossless 2× WebP is under 27 KB.
function LabelCapture({ view }: { view: (typeof VIEWS)[number]["id"] }) {
  if (view === "kanban") {
    return (
      <ProductWindow aspect="aspect-auto">
        <div
          role="region"
          aria-label="Kanban by priority"
          tabIndex={0}
          className="overflow-x-auto rounded-[inherit] focus-visible:shadow-focus-inset"
        >
          <Image
            unoptimized
            className="block h-auto w-[180%] max-w-[600px] sm:w-full sm:max-w-none"
            width={1280}
            height={736}
            src={ASSET.labelsBoard}
            alt="The Urgent and High columns show sessions from checkout-web, payments and auth-api, each with its own status."
            draggable={false}
          />
        </div>
      </ProductWindow>
    );
  }

  if (view === "filter") {
    return (
      <ProductWindow className="mx-auto max-w-[450px]" aspect="aspect-auto">
        <Image
          unoptimized
          src={ASSET.labelsFilter}
          alt="Priority is Urgent narrows the list to the sign-in redirect and failed payments."
          width={712}
          height={412}
          className="block h-auto w-full"
          draggable={false}
        />
      </ProductWindow>
    );
  }

  return (
    <div className="grid items-center gap-2 sm:grid-cols-[1.1fr_1fr]">
      <ProductWindow className="mx-auto w-full max-w-[420px]" aspect="aspect-auto">
        <Image
          unoptimized
          src={ASSET.labelsList}
          alt="The session list shows priority and area labels for each thread."
          width={712}
          height={664}
          className="block h-auto w-full"
          draggable={false}
        />
      </ProductWindow>
      <Image
        unoptimized
        src={ASSET.labelsPicker}
        alt="The sign-in session has Urgent in Priority and Web in Area."
        width={672}
        height={876}
        className="hidden h-auto w-full rounded-[14px] border border-site-light-150 shadow-[0_30px_80px_-10px_#000] sm:block"
        draggable={false}
      />
    </div>
  );
}

export function SessionLabels() {
  const [active, setActive] = useState("kanban");
  const selected = VIEWS.find(view => view.id === active) ?? VIEWS[0];
  return (
    <section
      id="session-labels"
      aria-label="Session labels"
      className={cn("relative isolate overflow-clip border-t py-24 md:py-36 lg:py-44", HAIRLINE)}
    >
      <Plate
        src={ASSET.ucSpec}
        className="right-0 bottom-0 -z-10 h-[55%] w-full opacity-70 [mask-image:linear-gradient(180deg,transparent,black_30%,black_75%,transparent)] min-[960px]:h-full min-[960px]:w-[70%] min-[960px]:[mask-image:radial-gradient(ellipse_at_70%_50%,black_25%,transparent_66%)]"
      />
      <Tabs
        value={selected.id}
        onValueChange={value => setActive(String(value))}
        className={cn(
          CONTAINER,
          "grid items-center gap-7 md:gap-12 min-[960px]:grid-cols-[0.82fr_1.18fr]"
        )}
      >
        <div>
          <Reveal>
            <LandingEyebrow icon={Tag}>Session labels</LandingEyebrow>
          </Reveal>
          <H2 className="max-w-[520px] md:text-[52px] lg:text-[56px] xl:text-[60px]">
            <ScrollWords text="See urgent work across projects." />
          </H2>
          <Lead className="max-w-[460px] min-h-[3lh] xl:min-h-[2lh]">{selected.copy}</Lead>
          <TabsList
            aria-label="Session label examples"
            className="mt-6 w-full max-w-[350px] gap-1 rounded-[14px] border border-site-light-120 bg-site-light-040 p-1 backdrop-blur-md sm:w-fit"
          >
            {VIEWS.map(view => (
              <TabsTrigger
                key={view.id}
                value={view.id}
                className="h-10 grow justify-center rounded-[10px] px-2 text-[14px] after:hidden data-active:bg-site-light-100 data-active:[&_svg]:text-brand-strong sm:px-4"
              >
                <view.icon className="mr-2 size-4" aria-hidden />
                {view.title}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
        <div className="relative mx-auto flex w-full min-w-0 max-w-[680px] items-center sm:aspect-[1.48]">
          <TabsContent
            key={selected.id}
            value={selected.id}
            tabIndex={selected.id === "kanban" ? -1 : 0}
            className="min-w-0"
          >
            <Entrance y={10} blur={0}>
              <LabelCapture view={selected.id} />
            </Entrance>
          </TabsContent>
        </div>
      </Tabs>
    </section>
  );
}
