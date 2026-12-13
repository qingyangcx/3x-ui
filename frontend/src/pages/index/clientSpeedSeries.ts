import type { ClientSpeedHistory } from '@/generated/zod';
import { TimeFormatter } from '@/utils';
import { rangedLabels } from './useOverviewHistory';

export interface ClientSpeedLines {
  labels: string[];
  lines: { email: string; name: string; down: (number | null)[]; latest: number; peak: number }[];
}

// Sparkline places values by index, and every server slot is one index, so x is
// the slot's time; a null slot (nothing sampled) must stay a gap, not a zero.
export function clientSpeedLines(history: ClientSpeedHistory): ClientSpeedLines {
  const times = Array.from({ length: history.count }, (_, i) => history.start + i * history.step);
  return {
    labels: history.step < 60 ? times.map(TimeFormatter.formatClock) : rangedLabels(times),
    lines: history.series.map((s) => {
      const sampled = s.down.filter((v): v is number => v !== null);
      return {
        email: s.email,
        name: s.comment?.trim() || s.email,
        down: s.down,
        latest: sampled.at(-1) ?? 0,
        peak: Math.max(0, ...sampled),
      };
    }),
  };
}
