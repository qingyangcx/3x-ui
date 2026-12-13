import { describe, expect, it } from 'vitest';

import { clientSpeedLines } from '@/pages/index/clientSpeedSeries';

const at = (month: number, day: number, h: number, m: number, s = 0) =>
  new Date(2026, month - 1, day, h, m, s).getTime() / 1000;

describe('clientSpeedLines', () => {
  it('labels every slot with its own time and keeps unsampled slots as null', () => {
    const got = clientSpeedLines({
      start: at(1, 2, 10, 0),
      step: 10,
      count: 4,
      series: [{ email: 'a', down: [null, 1000, null, 0] }],
    });
    expect(got).toEqual({
      labels: ['10:00:00', '10:00:10', '10:00:20', '10:00:30'],
      lines: [{ email: 'a', name: 'a', down: [null, 1000, null, 0], latest: 0, peak: 1000 }],
    });
  });

  // The current slot has no poll for its first seconds; the legend must not flash 0.
  it('reads the legend value from the newest sampled slot', () => {
    const got = clientSpeedLines({
      start: at(1, 2, 10, 0),
      step: 10,
      count: 3,
      series: [{ email: 'a', down: [null, 2048, null] }],
    });
    expect(got.lines[0].latest).toBe(2048);
  });

  it('labels minute slots by clock, with the date once the window spans days', () => {
    const got = clientSpeedLines({
      start: at(1, 1, 23, 36),
      step: 1440,
      count: 2,
      series: [],
    });
    expect(got.labels).toEqual(['01/01 23:36', '01/02 00:00']);
  });
});
