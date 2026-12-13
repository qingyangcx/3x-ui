import { screen, waitFor } from '@testing-library/react';
import type uPlot from 'uplot';
import { describe, expect, it, vi } from 'vitest';

import ClientSpeedCard from '@/pages/index/ClientSpeedCard';
import { HttpUtil } from '@/utils';
import { renderWithProviders } from './test-utils';

type Data = (number | null)[][];
const plots = vi.hoisted(() => [] as { opts: uPlot.Options; data: Data }[]);

vi.mock('uplot', () => ({
  default: class {
    static paths = { spline: () => 'spline', linear: () => 'linear' };
    static pxRatio = 1;
    constructor(opts: uPlot.Options, data: Data) {
      plots.push({ opts, data });
    }
    setData(data: Data) {
      plots[plots.length - 1].data = data;
    }
    setSize() {}
    redraw() {}
    destroy() {}
  },
}));

const COUNT = 130;
const slots = (values: Record<number, number>) =>
  Array.from({ length: COUNT }, (_, i) => values[i] ?? null);

describe('ClientSpeedCard', () => {
  // Two minutes after a restart the chart drew a lone bucket as nothing, and the 1h
  // view stretched a few buckets across the full width with a spline between them.
  it('plots every slot of the window in place, leaving unsampled ones as gaps', async () => {
    const a = slots({ 0: 512, 127: 1000, 128: 1500, 129: 2000 });
    const b = slots({ 129: 4096 });
    vi.spyOn(HttpUtil, 'get').mockResolvedValue({
      success: true,
      msg: '',
      obj: {
        start: 1_735_689_600,
        step: 10,
        count: COUNT,
        series: [
          { email: 'a', down: a },
          { email: 'b', down: b },
        ],
      },
    });

    renderWithProviders(<ClientSpeedCard isMobile={false} />);

    await waitFor(() => expect(plots.at(-1)?.data[0]).toHaveLength(COUNT));
    const { opts, data } = plots.at(-1)!;
    expect(data).toEqual([Array.from({ length: COUNT }, (_, i) => i), a, b]);

    for (const line of opts.series.slice(1)) {
      expect(line.spanGaps).toBe(false);
      expect(line.paths).toBe('linear');
    }
    const markers = (sidx: number) => {
      const filter = opts.series[sidx].points?.filter as uPlot.Series.Points.Filter;
      return typeof filter === 'function'
        ? filter({ data } as unknown as uPlot, sidx, false, null)
        : filter;
    };
    expect(markers(1)).toEqual([0]);
    expect(markers(2)).toEqual([129]);
  });

  // The legend listed bare emails, so nobody could tell whose line was whose.
  it('names a client by its comment, keeping the email for clients without one', async () => {
    vi.spyOn(HttpUtil, 'get').mockResolvedValue({
      success: true,
      msg: '',
      obj: {
        start: 1_735_689_600,
        step: 10,
        count: COUNT,
        series: [
          { email: '251365625@qq.com', comment: '  Alice phone ', down: slots({ 129: 1 }) },
          { email: 'sony-tv', comment: '   ', down: slots({ 129: 2 }) },
        ],
      },
    });

    renderWithProviders(<ClientSpeedCard isMobile={false} />);

    const alice = await screen.findByText('Alice phone');
    expect(alice.closest('[title]')?.getAttribute('title')).toBe('251365625@qq.com');
    expect(screen.queryByText('251365625@qq.com')).toBeNull();
    expect(screen.getByText('sony-tv')).toBeTruthy();
  });
});
