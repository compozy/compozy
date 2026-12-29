/** The cyan light of an always-on agent. `pulse`: its heartbeat runs. `off`: it is paused. */
export type AgentLight = "on" | "pulse" | "off";

/** The feet, as a share of the box. The ground point of a seat is here. */
export const FOOT = { x: 0.5, y: 0.9375 } as const;
