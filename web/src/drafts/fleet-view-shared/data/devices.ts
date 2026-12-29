/** The machine of each computer: what its icon shows and how the owner calls the model. */
import type { ComputerDevice } from "../contract";

export interface Machine {
  device: ComputerDevice;
  model: string;
}

const UNKNOWN: Machine = { device: "server", model: "Linux server" };

const MACHINES: Readonly<Record<string, Machine>> = {
  "MacBook Pro": { device: "macbook", model: "MacBook Pro" },
  studio: { device: "mac-studio", model: "Mac Studio" },
  devbox: { device: "pc-tower", model: "Linux PC" },
  "mini-build": { device: "mac-mini", model: "Mac mini" },
  "mac-mini-02": { device: "mac-mini", model: "Mac mini" },
  workstation: { device: "imac", model: "iMac" },
  "old-laptop": { device: "pc-laptop", model: "Windows laptop" },
  "hetzner-eu": { device: "cloud", model: "Cloud server" },
  "staging-eu": { device: "cloud", model: "Cloud server" },
  "gpu-vm": { device: "server", model: "GPU server" },
  "ci-runner-01": UNKNOWN,
  "build-farm-03": UNKNOWN,
  "qa-linux-04": UNKNOWN,
};

export function machineOf(name: string): Machine {
  return MACHINES[name] ?? UNKNOWN;
}

const plain = (text: string) => text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ");

/** The model, unless the name already says it: "mac-mini-02" is a Mac mini for everyone. */
export function modelLine({ name, model }: { name: string; model: string }): string | null {
  return plain(name).includes(plain(model)) ? null : model;
}
