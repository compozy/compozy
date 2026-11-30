import { useDaemonRecovery } from "../hooks/use-daemon-recovery";
import { DaemonRecoveryStatus } from "./daemon-recovery-status";

/** Mounts the menubar pill only while the runtime reports session recovery. */
export function DaemonRecoveryStatusHost() {
  const recovery = useDaemonRecovery();
  if (recovery === null) return null;
  return <DaemonRecoveryStatus recovery={recovery} />;
}
