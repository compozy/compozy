export function webviewCrashRecovery() {
  const crashes: number[] = [];
  return (now: number) => {
    while (crashes.length && now - crashes[0]! >= 30_000) crashes.shift();
    if (crashes.length >= 3) return { exhausted: true, delay: 0 };
    const delay = 250 * 2 ** crashes.length;
    crashes.push(now);
    return { exhausted: false, delay };
  };
}
