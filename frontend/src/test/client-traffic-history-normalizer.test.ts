import { describe, expect, it } from 'vitest';

import {
  normalizeClientTrafficHistory,
  toTrafficHistorySeries,
} from '@/lib/clients/traffic-history';

describe('normalizeClientTrafficHistory', () => {
  it('maps a well-formed payload straight through', () => {
    const info = normalizeClientTrafficHistory({
      email: 'client@example.com',
      range: '24h',
      points: [
        { t: 1735689600, up: 1024, down: 2048 },
        { t: 1735690200, up: 512, down: 256 },
      ],
    });
    expect(info).toEqual({
      email: 'client@example.com',
      range: '24h',
      points: [
        { t: 1735689600, up: 1024, down: 2048 },
        { t: 1735690200, up: 512, down: 256 },
      ],
    });
  });

  it('defaults missing or non-numeric point fields to zero instead of dropping the point', () => {
    const info = normalizeClientTrafficHistory({
      email: 'client@example.com',
      range: '24h',
      points: [{ t: 'not-a-number', up: null, down: undefined }],
    });
    expect(info.points).toEqual([{ t: 0, up: 0, down: 0 }]);
  });

  it('filters out non-object entries from a malformed points array', () => {
    const info = normalizeClientTrafficHistory({
      email: 'client@example.com',
      range: '24h',
      points: [null, 'garbage', 42, { t: 1, up: 1, down: 1 }],
    });
    expect(info.points).toEqual([{ t: 1, up: 1, down: 1 }]);
  });

  it('falls back to empty email/range and an empty points array for a non-object payload', () => {
    expect(normalizeClientTrafficHistory(null)).toEqual({ email: '', range: '', points: [] });
    expect(normalizeClientTrafficHistory('garbage')).toEqual({ email: '', range: '', points: [] });
    expect(normalizeClientTrafficHistory({ points: 'not-an-array' })).toEqual({
      email: '',
      range: '',
      points: [],
    });
  });
});

describe('toTrafficHistorySeries', () => {
  it('splits points into parallel up/down/label arrays, preserving order', () => {
    const series = toTrafficHistorySeries(
      [
        { t: 100, up: 1, down: 2 },
        { t: 200, up: 3, down: 4 },
      ],
      (t) => `@${t}`,
    );
    expect(series).toEqual({
      up: [1, 3],
      down: [2, 4],
      labels: ['@100', '@200'],
    });
  });
});
