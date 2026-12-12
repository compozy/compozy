import { createComponentImplementation } from "@a2ui/react";
import { Chart, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@compozy/ui";
import { z } from "zod3";

import { dynamicString, dynamicValue } from "./official-schemas";

export const officialTable = createComponentImplementation(
  {
    name: "Table",
    schema: z.object({
      columns: z.array(
        z.object({
          key: z.string(),
          label: dynamicString,
          align: z.enum(["start", "center", "end"]).optional(),
        })
      ),
      rows: z.array(z.object({ id: z.string().optional(), cells: z.array(dynamicValue) })),
    }),
  },
  ({ props }) => {
    const occurrences = new Map<string, number>();
    return (
      <Table>
        <TableHeader>
          <TableRow>
            {props.columns.map(column => (
              <TableHead key={column.key}>{column.label}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {props.rows.map(row => {
            const value = row.id ?? JSON.stringify(row.cells);
            const occurrence = occurrences.get(value) ?? 0;
            occurrences.set(value, occurrence + 1);
            return (
              <TableRow key={`${value}:${occurrence}`}>
                {props.columns.map((column, columnIndex) => (
                  <TableCell key={column.key}>{displayCell(row.cells[columnIndex])}</TableCell>
                ))}
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    );
  }
);

function displayCell(value: unknown) {
  if (value === null || value === undefined) return "";
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean")
    return String(value);
  return JSON.stringify(value);
}

export const officialChart = createComponentImplementation(
  {
    name: "Chart",
    schema: z.object({
      kind: z.enum(["bar", "line"]),
      series: z.array(z.object({ name: dynamicString, values: z.array(z.number()) })),
      categories: z.array(z.string()).optional(),
      valueLabel: dynamicString.optional(),
    }),
  },
  ({ props }) => (
    <Chart
      kind={props.kind}
      labels={
        props.categories ??
        Array.from(
          { length: Math.max(0, ...props.series.map(series => series.values.length)) },
          (_, index) => String(index + 1)
        )
      }
      series={props.series.map(series => ({ label: series.name, values: series.values }))}
      ariaLabel={props.valueLabel ?? "Chart"}
    />
  )
);
