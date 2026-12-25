import { useState, type CSSProperties, type ReactNode } from "react";
import { Button, Eyebrow, Input, Pill, buttonVariants, cn } from "@compozy/ui";
import { Check, Lock, ShoppingBag } from "@compozy/ui/icons";

import { checkout, origin, signIn } from "@/systems/browser/mocks/browser-fixtures";

import type { Target } from "./annotation-model";

type PageProps = {
  url?: string;
  disabled?: boolean;
  onTarget?: (target: Target, multiple: boolean) => void;
  selected?: readonly Target[];
  preview?: CSSProperties;
  snapshot?: boolean;
  cursor?: ReactNode;
};

export function StorePage(page: PageProps) {
  const { url = checkout, disabled } = page;
  const login = url.startsWith(signIn);
  const orders = url.includes("localhost:3000");
  const story = url.includes("localhost:6006");
  const known =
    login || orders || story || url.startsWith("http://localhost:5173") || url.startsWith(origin);

  if (!known)
    return (
      <div className="m-auto p-10 text-center text-muted-foreground">
        <p className="font-medium text-fg">No local preview for this address</p>
        <p className="mt-2 break-all">{url}</p>
      </div>
    );
  return (
    <div
      data-browser-page
      className="@container/page min-h-full w-full bg-canvas text-body text-fg"
    >
      <div className="mx-auto flex max-w-5xl items-center gap-3 border-b border-line px-6 py-5">
        <ShoppingBag className="size-5" />
        <strong className="text-heading tracking-tight">Northstar Supply</strong>
        <span className="ml-auto flex items-center gap-1.5 text-meta text-muted-foreground">
          <Lock className="size-3.5" /> {login ? "Team access" : "Secure checkout"}
        </span>
      </div>
      {login ? (
        <TeamSignIn disabled={disabled} />
      ) : (
        <OrderReview page={page} orders={orders} story={story} />
      )}
    </div>
  );
}

function CheckoutTarget({
  target,
  children,
  page,
}: {
  target: Target;
  children: ReactNode;
  page: PageProps;
}) {
  const { selected, preview, onTarget, disabled, cursor } = page;
  const highlighted = selected?.includes(target);
  return (
    <div
      data-target={target}
      className={cn(
        "relative min-w-0",
        onTarget && "group/target cursor-crosshair hover:outline-2 hover:outline-info",
        highlighted && "outline-2 outline-info"
      )}
      style={highlighted ? preview : undefined}
    >
      {onTarget && (
        <Pill
          tone="info"
          className={cn(
            "pointer-events-none absolute bottom-full left-0 mb-1",
            !highlighted && "hidden group-hover/target:flex"
          )}
        >
          {target === "PayButton" ? "button" : "div"} · {target}
        </Pill>
      )}
      <div inert={!!onTarget || disabled}>{children}</div>
      {onTarget && (
        <Button
          type="button"
          variant="ghost"
          aria-label={"Select " + target}
          aria-pressed={!!highlighted}
          disabled={disabled}
          className="absolute inset-0 h-full w-full cursor-crosshair rounded-none p-0 opacity-0 focus-visible:bg-transparent focus-visible:opacity-100"
          onClick={event => onTarget(target, event.shiftKey)}
        />
      )}
      {target === "PayButton" && cursor}
    </div>
  );
}

function TeamSignIn({ disabled }: Pick<PageProps, "disabled">) {
  const [signed, setSigned] = useState(false);
  return (
    <div className="mx-auto max-w-sm space-y-5 px-6 py-12">
      <Eyebrow>Northstar · Staging</Eyebrow>
      <h2 className="text-detail-h1 font-semibold">
        {signed ? "Signed in" : "Verify your identity"}
      </h2>
      <p className="text-muted-foreground">QA workspace · Access for your team</p>
      {!signed && (
        <>
          <Input readOnly value="••••••••••••" aria-label="Protected sign-in" />
          <Button className="w-full" disabled={disabled} onClick={() => setSigned(true)}>
            Confirm sign-in
          </Button>
        </>
      )}
    </div>
  );
}

function orderHeading(orders: boolean, story: boolean, paid: boolean) {
  if (orders) return "Order history";
  if (story) return "Payment form";
  return paid ? "Order confirmed" : "Review your order";
}

function OrderReview({
  page,
  orders,
  story,
}: {
  page: PageProps;
  orders: boolean;
  story: boolean;
}) {
  const { selected, preview, snapshot, url = checkout } = page;
  const [paid, setPaid] = useState(() => url.endsWith("/confirmation"));
  function area(target: Target, children: ReactNode) {
    return (
      <CheckoutTarget target={target} page={page}>
        {children}
      </CheckoutTarget>
    );
  }
  return (
    <div className="mx-auto grid max-w-5xl gap-7 px-6 py-6 @2xl/page:grid-cols-[1.15fr_1fr] @2xl/page:gap-12 @2xl/page:py-10">
      <section className="min-w-0 space-y-6">
        {area(
          "OrderTitle",
          <h1 className="text-detail-h1 font-semibold">{orderHeading(orders, story, paid)}</h1>
        )}
        <div className="flex items-center gap-5">
          <div className="grid size-24 shrink-0 place-items-center rounded-lg bg-surface-2">
            <svg
              viewBox="0 0 92 92"
              aria-label="Alpine daypack"
              role="img"
              className="size-20 text-fg-2"
            >
              <path
                d="M37 21V12Q46 6 55 12V21M24 34Q12 43 17 73M68 34Q80 43 75 73"
                stroke="currentColor"
                strokeWidth="5"
                strokeLinecap="round"
                fill="none"
              />
              <path d="M20 40Q20 18 46 16Q72 18 72 40V77Q46 86 20 77Z" fill="currentColor" />
              <path
                d="M22 35Q46 48 70 35M27 58H65V74H27ZM30 32V47M62 32V47"
                stroke="var(--color-canvas)"
                strokeWidth="2"
                fill="none"
              />
              <path d="M39 32L46 24L53 32Z" fill="var(--color-canvas)" />
            </svg>
          </div>
          <div className="flex-1">
            <strong>Alpine daypack</strong>
            <p className="mt-1 text-muted-foreground">Graphite · 18 L</p>
            <p className="mt-1 text-meta">Qty 1</p>
          </div>
          <span className="tabular-nums">$128.00</span>
        </div>
        {area(
          "ShippingAddress",
          <div className="space-y-2 border-t border-line pt-5">
            <h2 className="font-medium">Delivery address</h2>
            <p className="text-muted-foreground">
              Casey Morgan
              <br />
              128 Juniper Lane
              <br />
              Portland, OR 97205
            </p>
          </div>
        )}
      </section>
      <section className="min-w-0 space-y-5 rounded-lg bg-sunken p-6">
        <h2 className="text-heading font-medium">Order summary</h2>
        {["Subtotal", "Standard shipping", "Tax"].map((line, i) => (
          <div key={line} className="flex justify-between text-muted-foreground">
            <span>{line}</span>
            <span className="tabular-nums">{["$128.00", "$8.00", "$0.00"][i]}</span>
          </div>
        ))}
        {area(
          "OrderTotal",
          <div className="flex justify-between border-t border-line pt-4 font-semibold">
            <span>Total</span>
            <span>$136.00</span>
          </div>
        )}
        {paid || orders ? (
          <Pill tone="success">
            <Check className="size-3" />
            Payment received
          </Pill>
        ) : (
          area(
            "PayButton",
            snapshot ? (
              <span className={cn(buttonVariants({ size: "cta-lg" }), "w-full")}>Pay $136.00</span>
            ) : (
              <Button
                size="cta-lg"
                className="w-full"
                onClick={() => setPaid(true)}
                style={selected?.includes("PayButton") ? preview : undefined}
              >
                Pay $136.00
              </Button>
            )
          )
        )}
      </section>
    </div>
  );
}

export function PageImage() {
  return (
    <div
      className="pointer-events-none relative aspect-video w-full overflow-hidden rounded-md border border-line bg-canvas"
      aria-label="Checkout screenshot"
      role="img"
    >
      <div inert className="absolute top-0 left-0 w-[400%] origin-top-left scale-25">
        <StorePage disabled snapshot />
      </div>
    </div>
  );
}
