import { createComponentImplementation } from "@a2ui/react";
import { cn } from "@compozy/ui";
import { z } from "zod3";

import { SurfaceMarkdown } from "./markdown";
import { dynamicString } from "./official-schemas";

export const officialText = createComponentImplementation(
  {
    name: "Text",
    schema: z.object({
      text: dynamicString,
      variant: z.enum(["caption", "body"]).optional(),
    }),
  },
  ({ props }) => (
    <div
      className={cn(props.variant === "caption" && "text-transcript-caption text-muted-foreground")}
    >
      <SurfaceMarkdown text={props.text ?? ""} />
    </div>
  )
);
