import * as m from "@compozy/i18n/messages/site_computers";
import type { Locale } from "@compozy/i18n";
/** Data for the landing Computers showcase (`remote-computers-09-computers-section`, ADR-014 §2). */

export type ShowcaseTab = "computers" | "run-on" | "phone";

export type ComputerStatus = "connected" | "needs_attention" | "connecting" | "disabled";

export interface LandingComputer {
  readonly id: string;
  readonly name: string;
  readonly platform: "macos" | "linux";
  readonly status: ComputerStatus;
  readonly routeLabel: string;
  readonly routesCount: number;
  readonly cpuPercent: number;
  readonly memPercent: number;
  readonly enabled: boolean;
  readonly attentionHint?: string;
}

export const computersFor = (locale: Locale): readonly LandingComputer[] => [
  {
    id: "cmp_studio",
    name: "studio",
    platform: "macos",
    status: "connected",
    routeLabel: "via LAN · 10.0.0.18",
    routesCount: 2,
    cpuPercent: 18,
    memPercent: 34,
    enabled: true,
  },
  {
    id: "cmp_devbox",
    name: "devbox",
    platform: "linux",
    status: "connected",
    routeLabel: "via SSH · pedro@10.0.0.42",
    routesCount: 3,
    cpuPercent: 46,
    memPercent: 52,
    enabled: true,
  },
  {
    id: "cmp_mini",
    name: "mini-build",
    platform: "macos",
    status: "needs_attention",
    routeLabel: m.site_computers_hosted({}, { locale }),
    routesCount: 1,
    cpuPercent: 12,
    memPercent: 28,
    enabled: true,
    attentionHint: m.site_computers_signed_out({}, { locale }),
  },
  {
    id: "cmp_hetzner",
    name: "hetzner-eu",
    platform: "linux",
    status: "connecting",
    routeLabel: "via SSH · root@hetzner-eu",
    routesCount: 2,
    cpuPercent: 64,
    memPercent: 71,
    enabled: true,
  },
];

export interface FleetCandidate {
  readonly id: string;
  readonly name: string;
  readonly cpuPercent: number;
  readonly memPercent: number;
  readonly winner?: boolean;
}

export const FLEET_CANDIDATES: readonly FleetCandidate[] = [
  { id: "cmp_studio", name: "studio", cpuPercent: 18, memPercent: 34, winner: true },
  { id: "local", name: "MacBook Pro", cpuPercent: 32, memPercent: 58 },
  { id: "cmp_devbox", name: "devbox", cpuPercent: 46, memPercent: 52 },
];

export const PHONE_HOSTED_URL = "https://studio-4a2b.compozy.run";

export const phonePoints = (locale: Locale): readonly string[] => [
  m.site_computers_app({}, { locale }),
  m.site_computers_permissions({}, { locale }),
  m.site_computers_switch({}, { locale }),
];

export interface PhoneSessionRow {
  readonly id: string;
  readonly title: string;
  readonly project: string;
  readonly status: "Needs you" | "Working" | "Done";
  readonly detail: string;
}

export const phoneSessions = (locale: Locale): readonly PhoneSessionRow[] => [
  {
    id: "sess_1",
    title: m.site_computers_retry({}, { locale }),
    project: "api",
    status: "Needs you",
    detail: m.site_computers_command({}, { locale }),
  },
  {
    id: "sess_2",
    title: m.site_computers_index({}, { locale }),
    project: "api",
    status: "Working",
    detail: m.site_computers_tests({}, { locale }),
  },
  {
    id: "sess_3",
    title: m.site_computers_audit({}, { locale }),
    project: "web",
    status: "Done",
    detail: m.site_computers_review({}, { locale }),
  },
];
