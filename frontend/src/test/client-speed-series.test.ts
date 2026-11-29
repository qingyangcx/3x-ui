import { describe, expect, it } from 'vitest';

import { alignClientSpeedSeries } from '@/pages/index/clientSpeedSeries';

describe('alignClientSpeedSeries', () => {
  // Sparkline pairs values by index, so a client that was idle (no bucket) for part
  // of the window would otherwise slide its curve onto the wrong timestamps.
  it('puts every client on one shared time axis, zero-filling missing buckets', () => {
    const got = alignClientSpeedSeries([
      { email: 'sony-tv', points: [{ t: 120, down: 30 }] },
      {
        email: 'windows-nanjing',
        points: [
          { t: 60, down: 10 },
          { t: 180, down: 20 },
        ],
      },
    ]);
    expect(got).toEqual({
      times: [60, 120, 180],
      lines: [
        { email: 'sony-tv', down: [0, 30, 0] },
        { email: 'windows-nanjing', down: [10, 0, 20] },
      ],
    });
  });

  it('keeps only the newest maxPoints buckets of the shared axis', () => {
    const got = alignClientSpeedSeries(
      [
        { email: 'a', points: [{ t: 60, down: 1 }] },
        {
          email: 'b',
          points: [
            { t: 120, down: 2 },
            { t: 180, down: 3 },
          ],
        },
      ],
      2,
    );
    expect(got).toEqual({
      times: [120, 180],
      lines: [
        { email: 'a', down: [0, 0] },
        { email: 'b', down: [2, 3] },
      ],
    });
  });
});
