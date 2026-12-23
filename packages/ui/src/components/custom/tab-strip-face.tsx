"use client";

import type * as React from "react";

import { cn } from "../../lib/utils";

export interface TabFaceProps {
  title: string;
  icon: React.ReactNode;
  detail?: string;
  preview?: boolean;
  missing?: boolean;
  mark?: React.ReactNode;
  pinned?: boolean;
}

/** What a tab shows: its icon, title and mark. A pinned tab keeps the icon, with the mark on it. */
export function TabFace({ title, icon, detail, preview, missing, mark, pinned }: TabFaceProps) {
  if (pinned) {
    return (
      <span className="relative grid size-4 shrink-0 place-items-center">
        {icon}
        {mark ? (
          <span className="absolute -end-1 -top-1 grid place-items-center rounded-pill bg-canvas p-px">
            {mark}
          </span>
        ) : null}
      </span>
    );
  }
  return (
    <>
      <span className="grid size-4 shrink-0 place-items-center">{icon}</span>
      <span className="flex min-w-0 flex-1 items-baseline gap-1.5">
        <span
          className={cn(
            "min-w-0 truncate",
            // The room lets the last slanted letter lean out without a cut.
            preview && "pe-0.5 italic",
            missing && "text-muted-foreground line-through"
          )}
        >
          {title}
        </span>
        {detail ? (
          <span className="min-w-6 shrink-[3] truncate text-meta font-normal text-muted-foreground">
            {detail}
          </span>
        ) : null}
      </span>
      {mark ? <span className="grid shrink-0">{mark}</span> : null}
    </>
  );
}
