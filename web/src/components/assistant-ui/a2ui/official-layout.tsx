import { createComponentImplementation } from "@a2ui/react";
import { Card, CardContent, Separator, cn } from "@compozy/ui";
import { Fragment } from "react";
import { z } from "zod3";

import { childList, componentId } from "./official-schemas";

type Child = string | { id: string; basePath: string };

function layout(name: "Row" | "Column" | "List") {
  return createComponentImplementation(
    {
      name,
      schema: z.object({
        children: childList,
        direction: z.enum(["horizontal", "vertical"]).optional(),
        align: z.enum(["start", "center", "end", "stretch"]).optional(),
        justify: z
          .enum(["start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly", "stretch"])
          .optional(),
      }),
    },
    ({ props, buildChild }) => {
      // The node resolver expands templates to child tokens with their data paths.
      const children = props.children as unknown as Child[];
      const direction =
        name === "Row" || (name === "List" && props.direction === "horizontal")
          ? "flex-row"
          : "flex-col";
      const align = {
        start: "items-start",
        center: "items-center",
        end: "items-end",
        stretch: "items-stretch",
      };
      const justify = {
        start: "justify-start",
        center: "justify-center",
        end: "justify-end",
        spaceBetween: "justify-between",
        spaceAround: "justify-around",
        spaceEvenly: "justify-evenly",
        stretch: "justify-stretch",
      };
      return (
        <div
          className={cn(
            "flex min-w-0 gap-2",
            direction,
            align[props.align ?? "stretch"],
            justify[props.justify ?? "start"]
          )}
        >
          {children.map(child => {
            const id = typeof child === "string" ? child : child.id;
            const basePath = typeof child === "string" ? undefined : child.basePath;
            return <Fragment key={`${id}:${basePath ?? ""}`}>{buildChild(id, basePath)}</Fragment>;
          })}
        </div>
      );
    }
  );
}

export const officialRow = layout("Row");
export const officialColumn = layout("Column");
export const officialList = layout("List");

export const officialCard = createComponentImplementation(
  { name: "Card", schema: z.object({ child: componentId }) },
  ({ props, buildChild }) => (
    <Card size="sm" className="w-full">
      <CardContent>{buildChild(props.child)}</CardContent>
    </Card>
  )
);

export const officialDivider = createComponentImplementation(
  { name: "Divider", schema: z.object({ axis: z.enum(["horizontal", "vertical"]).optional() }) },
  ({ props }) => <Separator orientation={props.axis === "vertical" ? "vertical" : "horizontal"} />
);
