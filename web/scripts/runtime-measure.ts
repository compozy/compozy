export function measure(name: string, iterations: number, run: () => number) {
  let checksum = 0;
  const batch = () => {
    const start = performance.now();
    for (let i = 0; i < iterations; i++) checksum += run();
    return (performance.now() - start) / iterations;
  };
  for (let i = 0; i < 3; i++) batch();
  const ms = Array.from({ length: 9 }, batch);
  const medianMs = [...ms].sort((a, b) => a - b)[4];
  console.log(JSON.stringify({ name, iterations, medianMs, ms, checksum }));
}
