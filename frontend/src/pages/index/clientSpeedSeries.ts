import type { ClientSpeedSeries } from '@/generated/zod';

export interface ClientSpeedLines {
  times: number[];
  lines: { email: string; down: number[] }[];
}

// Clients start and go idle at different times; Sparkline pairs values by index,
// so every line is laid onto the union of bucket times with gaps as zero.
export function alignClientSpeedSeries(
  series: ClientSpeedSeries[],
  maxPoints = 60,
): ClientSpeedLines {
  const times = [...new Set(series.flatMap((s) => s.points.map((p) => p.t)))]
    .sort((a, b) => a - b)
    .slice(-maxPoints);
  return {
    times,
    lines: series.map((s) => {
      const byTime = new Map(s.points.map((p) => [p.t, p.down]));
      return { email: s.email, down: times.map((t) => byTime.get(t) ?? 0) };
    }),
  };
}
