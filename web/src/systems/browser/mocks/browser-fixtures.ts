export const workspace = "northstar";
export const checkout = "http://localhost:5173/checkout";
export const origin = "https://staging.northstar.example";
export const signIn = origin + "/login";
export const session = "Review checkout";
export const secretRef = "vault:browser/staging-password";
export const engine = "158.0.8127.88";
export const servers = [
  { port: 5173, process: "Vite", session, branch: "fix/checkout" },
  { port: 6006, process: "Storybook", session, branch: "fix/checkout" },
  { port: 3000, process: "Next.js", session: "Order history", branch: "orders" },
];
export const tabs = [
  {
    title: "Checkout · Northstar",
    url: checkout,
    detail: "Atlas is driving · Checkout Loop",
    state: "agent",
  },
  {
    title: "Team sign-in",
    url: signIn,
    detail: "Staging · Browser profile staging-admin",
    state: "login",
  },
  {
    title: "Order history",
    url: "http://localhost:3000/orders",
    detail: "Mac Studio · Order history",
    state: "remote",
  },
];
export const recent = [
  { title: "Order confirmation", url: origin + "/confirmation", age: "12 min ago" },
  { title: "Checkout · Northstar", url: checkout, age: "32 min ago" },
  { title: "Payment form · Storybook", url: "http://localhost:6006", age: "Yesterday" },
];
export const zoomSteps = [
  25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500,
];
