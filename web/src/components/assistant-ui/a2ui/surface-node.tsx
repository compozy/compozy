import {
  Button,
  Card,
  CardContent,
  Chart,
  Checkbox,
  Input,
  Label,
  Pill,
  Progress,
  Separator,
  Slider,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Textarea,
  cn,
} from "@compozy/ui";
import type { ReactNode } from "react";

import type { SurfaceComponent } from "@/systems/session/lib/surface-payload";
import { SurfaceMarkdown } from "./markdown";
import {
  childRefs,
  isDataBinding,
  resolveBoolean,
  resolveNumber,
  resolveString,
  resolveStringList,
  resolveValue,
  writePointer,
} from "./surface-data";

export interface SurfaceActionEvent {
  componentId: string;
  name: string;
  context: Record<string, unknown>;
  userMessage?: string;
}

export interface SurfaceRenderContext {
  components: Map<string, SurfaceComponent>;
  model: unknown;
  disabled: boolean;
  onModelChange: (next: unknown) => void;
  onAction: (event: SurfaceActionEvent) => void;
}

const MAX_NESTING = 24;

/** Renders one component id from a surface tree, guarding against cycles and depth. */
export function SurfaceNode({
  id,
  ctx,
  depth = 0,
}: {
  id: string;
  ctx: SurfaceRenderContext;
  depth?: number;
}): ReactNode {
  const component = ctx.components.get(id);
  if (!component) return <UnresolvedComponent id={id} />;
  if (depth > MAX_NESTING) return <UnresolvedComponent id={id} />;
  const renderers: Record<
    string,
    (component: SurfaceComponent, ctx: SurfaceRenderContext) => ReactNode
  > = {
    Text: renderText,
    Row: (item, context) => renderFlex(item, context, "row", depth),
    Column: (item, context) => renderFlex(item, context, "column", depth),
    List: (item, context) => renderFlex(item, context, "list", depth),
    Card: (item, context) => renderCard(item, context, depth),
    Divider: renderDivider,
    Pill: renderPill,
    Button: (item, context) => renderButton(item, context, depth),
    TextField: renderTextField,
    CheckBox: renderCheckBox,
    ChoicePicker: (item, context) => renderChoicePicker(item, context),
    Slider: renderSlider,
    Table: renderTable,
    Chart: renderChart,
    ProgressBar: renderProgressBar,
  };
  const renderer = renderers[component.component];
  if (!renderer) return <UnsupportedSurface component={component} />;
  return <>{withA11y(component, renderer(component, ctx))}</>;
}

function renderChildren(
  component: SurfaceComponent,
  ctx: SurfaceRenderContext,
  depth: number
): ReactNode {
  return childRefs(component.children, ctx.model).map(ref => (
    <SurfaceNode ctx={ctx} depth={depth + 1} id={ref.id} key={ref.key} />
  ));
}

function renderText(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const caption = component.variant === "caption";
  return (
    <div className={cn(caption && "text-caption text-muted-foreground")}>
      <SurfaceMarkdown text={resolveString(component.text, ctx.model)} />
    </div>
  );
}

function renderFlex(
  component: SurfaceComponent,
  ctx: SurfaceRenderContext,
  layout: "row" | "column" | "list",
  depth: number
): ReactNode {
  const align = typeof component.align === "string" ? component.align : "stretch";
  const justify = typeof component.justify === "string" ? component.justify : "start";
  const direction =
    layout === "row"
      ? "flex-row"
      : layout === "list" && component.direction === "horizontal"
        ? "flex-row"
        : "flex-col";
  return (
    <div
      className={cn(
        "flex min-w-0 gap-2",
        direction,
        alignClass(align),
        justifyClass(justify),
        layout === "list" && "list-none p-0"
      )}
    >
      {renderChildren(component, ctx, depth)}
    </div>
  );
}

function renderCard(
  component: SurfaceComponent,
  ctx: SurfaceRenderContext,
  depth: number
): ReactNode {
  const child = typeof component.child === "string" ? component.child : "";
  return (
    <Card size="sm" className="w-full">
      <CardContent>
        {child ? <SurfaceNode ctx={ctx} depth={depth + 1} id={child} /> : null}
      </CardContent>
    </Card>
  );
}

function renderDivider(component: SurfaceComponent): ReactNode {
  return <Separator orientation={component.axis === "vertical" ? "vertical" : "horizontal"} />;
}

const PILL_TONES = {
  neutral: "neutral",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

function renderPill(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const tone = PILL_TONES[(component.tone as keyof typeof PILL_TONES) ?? "neutral"] ?? "neutral";
  return <Pill tone={tone}>{resolveString(component.label, ctx.model)}</Pill>;
}

const BUTTON_VARIANTS = {
  default: "secondary",
  primary: "primary",
  destructive: "destructive",
  borderless: "link",
} as const;

function renderButton(
  component: SurfaceComponent,
  ctx: SurfaceRenderContext,
  depth: number
): ReactNode {
  const child = typeof component.child === "string" ? component.child : "";
  const disabled = ctx.disabled || resolveBoolean(component.disabled, ctx.model);
  const variant =
    BUTTON_VARIANTS[(component.variant as keyof typeof BUTTON_VARIANTS) ?? "default"] ??
    "secondary";
  const event = actionEvent(component);
  return (
    <Button
      disabled={disabled}
      onClick={() => {
        if (!event || disabled) return;
        ctx.onAction({
          componentId: component.id,
          name: event.name,
          context: event.context,
          userMessage: event.userMessage,
        });
      }}
      type="button"
      variant={variant}
    >
      {child ? <SurfaceNode ctx={ctx} depth={depth + 1} id={child} /> : event?.name}
    </Button>
  );
}

function actionEvent(
  component: SurfaceComponent
): { name: string; context: Record<string, unknown>; userMessage?: string } | null {
  const action = component.action;
  if (!isRecord(action) || !isRecord(action.event)) return null;
  const name = typeof action.event.name === "string" ? action.event.name : "";
  if (!name) return null;
  const context = isRecord(action.event.context) ? action.event.context : {};
  const userMessage =
    typeof action.event.userMessage === "string" ? action.event.userMessage : undefined;
  return { name, context, userMessage };
}

function renderTextField(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const binding = component.value;
  const label = resolveString(component.label, ctx.model);
  const long = component.variant === "longText";
  const value = resolveString(component.value, ctx.model);
  const update = (next: string) => {
    if (isDataBinding(binding)) ctx.onModelChange(writePointer(ctx.model, binding["@path"], next));
  };
  const shared = {
    "aria-label": label,
    disabled: ctx.disabled,
    placeholder: resolveString(component.placeholder, ctx.model, undefined as unknown as string),
    value,
    onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      update(event.target.value),
  };
  return (
    <div className="flex w-full flex-col gap-1.5">
      {label ? <Label>{label}</Label> : null}
      {long ? (
        <Textarea {...shared} />
      ) : (
        <Input
          {...shared}
          inputMode={component.variant === "number" ? "numeric" : undefined}
          type={component.variant === "obscured" ? "password" : "text"}
        />
      )}
    </div>
  );
}

function renderCheckBox(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const binding = component.value;
  const label = resolveString(component.label, ctx.model);
  const checked = resolveBoolean(component.value, ctx.model);
  return (
    <div className="flex items-center gap-2">
      <Checkbox
        aria-label={label}
        checked={checked}
        disabled={ctx.disabled}
        id={`check-${component.id}`}
        onCheckedChange={next => {
          if (isDataBinding(binding))
            ctx.onModelChange(writePointer(ctx.model, binding["@path"], next === true));
        }}
      />
      <Label htmlFor={`check-${component.id}`}>{label}</Label>
    </div>
  );
}

function renderChoicePicker(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const options: Array<{ label: string; value: string }> = [];
  if (Array.isArray(component.options)) {
    for (const option of component.options) {
      if (!isRecord(option)) continue;
      options.push({
        label: resolveString(option.label, ctx.model),
        value: typeof option.value === "string" ? option.value : "",
      });
    }
  }
  const binding = component.value;
  const selected = resolveStringList(component.value, ctx.model);
  const selectedSet = new Set(selected);
  const multiple = component.variant === "multipleSelection";
  const toggle = (value: string, checked: boolean) => {
    if (!isDataBinding(binding)) return;
    const next = multiple
      ? checked
        ? [...selected, value]
        : selected.filter(item => item !== value)
      : checked
        ? [value]
        : [];
    ctx.onModelChange(writePointer(ctx.model, binding["@path"], next));
  };
  return (
    <fieldset className="flex flex-col gap-1.5 border-0 p-0">
      <legend className="text-caption text-muted-foreground">
        {resolveString(component.label, ctx.model)}
      </legend>
      {options.map(option => (
        <div className="flex items-center gap-2" key={option.value}>
          <Checkbox
            aria-label={option.label}
            checked={selectedSet.has(option.value)}
            disabled={ctx.disabled}
            id={`choice-${component.id}-${option.value}`}
            onCheckedChange={next => toggle(option.value, next === true)}
          />
          <Label htmlFor={`choice-${component.id}-${option.value}`}>{option.label}</Label>
        </div>
      ))}
    </fieldset>
  );
}

function renderSlider(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const binding = component.value;
  const min = resolveNumber(component.min, ctx.model, 0);
  const max = resolveNumber(component.max, ctx.model, 100);
  const steps = resolveNumber(component.steps, ctx.model, 0);
  const value = resolveNumber(component.value, ctx.model, min);
  const step = steps > 0 ? (max - min) / steps : undefined;
  return (
    <div className="flex w-full flex-col gap-1.5">
      <Label>{resolveString(component.label, ctx.model)}</Label>
      <Slider
        aria-label={resolveString(component.label, ctx.model, "Slider")}
        disabled={ctx.disabled}
        max={max}
        min={min}
        onValueChange={next => {
          const resolved = Array.isArray(next) ? next[0] : next;
          if (isDataBinding(binding) && typeof resolved === "number") {
            ctx.onModelChange(writePointer(ctx.model, binding["@path"], resolved));
          }
        }}
        step={step}
        value={value}
      />
    </div>
  );
}

function renderTable(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const columns = (Array.isArray(component.columns) ? component.columns : []).filter(isRecord);
  const rows = (Array.isArray(component.rows) ? component.rows : []).filter(isRecord);
  return (
    <Table>
      <TableHeader>
        <TableRow>
          {columns.map(column => (
            <TableHead key={String(column.key)}>{resolveString(column.label, ctx.model)}</TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row, rowIndex) => {
          const cells = Array.isArray(row.cells) ? row.cells : [];
          return (
            <TableRow key={typeof row.id === "string" ? row.id : `row-${rowIndex}`}>
              {columns.map((_, columnIndex) => (
                <TableCell key={`cell-${columnIndex}`}>
                  {renderCell(resolveValue(cells[columnIndex], ctx.model))}
                </TableCell>
              ))}
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

function renderCell(value: unknown): ReactNode {
  if (value === null || value === undefined) return "";
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  return <code className="font-mono text-code">{JSON.stringify(value)}</code>;
}

function renderChart(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const series: Array<{ name: string; values: number[] }> = [];
  if (Array.isArray(component.series)) {
    for (const item of component.series) {
      if (!isRecord(item)) continue;
      const values: number[] = [];
      if (Array.isArray(item.values)) {
        for (const value of item.values) {
          if (typeof value === "number" && Number.isFinite(value)) values.push(value);
        }
      }
      series.push({ name: resolveString(item.name, ctx.model), values });
    }
  }
  const categories = Array.isArray(component.categories)
    ? component.categories.filter((item): item is string => typeof item === "string")
    : undefined;
  return (
    <Chart
      categories={categories}
      kind={component.kind === "line" ? "line" : "bar"}
      series={series}
      valueLabel={resolveString(component.valueLabel, ctx.model, undefined as unknown as string)}
    />
  );
}

const PROGRESS_TONES = {
  neutral: "brand",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

function renderProgressBar(component: SurfaceComponent, ctx: SurfaceRenderContext): ReactNode {
  const value = Math.min(1, Math.max(0, resolveNumber(component.value, ctx.model, 0)));
  const label = resolveString(component.label, ctx.model);
  const tone =
    PROGRESS_TONES[(component.tone as keyof typeof PROGRESS_TONES) ?? "neutral"] ?? "brand";
  return (
    <div className="flex w-full flex-col gap-1">
      {label ? <span className="text-caption text-muted-foreground">{label}</span> : null}
      <Progress aria-label={label || "Progress"} tone={tone} value={Math.round(value * 100)} />
    </div>
  );
}

function withA11y(component: SurfaceComponent, node: ReactNode): ReactNode {
  const accessibility = isRecord(component["@accessibility"]) ? component["@accessibility"] : null;
  if (!accessibility) return node;
  const live = typeof accessibility.live === "string" ? accessibility.live : "off";
  const label = typeof accessibility.label === "string" ? accessibility.label : undefined;
  if (live === "off" && !label) return node;
  const ariaLive = live === "off" ? undefined : (live as "polite" | "assertive");
  return (
    <div aria-label={label} aria-live={ariaLive} role="group">
      {node}
    </div>
  );
}

function UnresolvedComponent({ id }: { id: string }) {
  return (
    <div className="rounded-md border border-dashed border-line-soft p-2 text-caption text-muted-foreground">
      Missing component {id}
    </div>
  );
}

/** A surface that names a component outside compozy/ui/v1; raw props are never shown. */
export function UnsupportedSurface({ component }: { component: SurfaceComponent }) {
  return (
    <div className="rounded-md border border-line-soft p-3 text-small-body" role="status">
      <p className="font-medium">Unsupported surface</p>
      <p className="text-caption text-muted-foreground">
        Component {component.component} is outside compozy/ui/v1.
      </p>
    </div>
  );
}

function alignClass(align: string): string {
  switch (align) {
    case "center":
      return "items-center";
    case "end":
      return "items-end";
    case "start":
      return "items-start";
    default:
      return "items-stretch";
  }
}

function justifyClass(justify: string): string {
  switch (justify) {
    case "center":
      return "justify-center";
    case "end":
      return "justify-end";
    case "spaceBetween":
      return "justify-between";
    case "spaceAround":
      return "justify-around";
    case "spaceEvenly":
      return "justify-evenly";
    case "stretch":
      return "justify-stretch";
    default:
      return "justify-start";
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
