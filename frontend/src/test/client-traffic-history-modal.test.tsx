import { fireEvent, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import ClientTrafficHistoryModal from '@/components/clients/ClientTrafficHistoryModal';
import { HttpUtil } from '@/utils';
import { renderWithProviders } from './test-utils';

// The Select sits in a Modal title; rc-trigger's animation clone duplicates the fixed
// test id, so this walks up from the live combobox instead of chooseSelectOption.
function chooseRangeOption(optionText: string) {
  const combobox = screen.getByRole('combobox', { name: 'Traffic history range' });
  const selectRoot = combobox.closest('.ant-select') as HTMLElement;
  fireEvent.mouseDown(selectRoot.querySelector('.ant-select-selector') ?? selectRoot);
  const option = Array.from(document.querySelectorAll('.ant-select-item-option')).find(
    (o) => (o.getAttribute('title') ?? o.textContent ?? '').trim() === optionText,
  );
  if (!option) throw new Error(`Option '${optionText}' not found`);
  fireEvent.click(option);
}

const plots = vi.hoisted(() => [] as { data: number[][] }[]);

vi.mock('uplot', () => ({
  default: class {
    static paths = { spline: () => undefined };
    static pxRatio = 1;
    constructor(_opts: unknown, data: number[][], _container: HTMLElement) {
      plots.push({ data });
    }
    setData(data: number[][]) {
      plots[plots.length - 1].data = data;
    }
    setSize() {}
    redraw() {}
    destroy() {}
  },
}));

function pointsFor(range: string) {
  const perRange: Record<string, { t: number; up: number; down: number }[]> = {
    '24h': [
      { t: 1, up: 10, down: 20 },
      { t: 2, up: 30, down: 40 },
    ],
    '7d': [{ t: 3, up: 99, down: 88 }],
  };
  return perRange[range] ?? [];
}

describe('ClientTrafficHistoryModal', () => {
  it('fetches the 24h range by default and charts its up/down series', async () => {
    const getSpy = vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
      const range = new URL(url, 'http://x').searchParams.get('range') ?? '24h';
      return {
        success: true,
        msg: '',
        obj: { email: 'client@example.com', range, points: pointsFor(range) },
      };
    });

    renderWithProviders(
      <ClientTrafficHistoryModal open email="client@example.com" onClose={() => {}} />,
    );

    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledWith(
        expect.stringContaining('/panel/api/clients/trafficHistory/client%40example.com'),
        undefined,
        expect.objectContaining({ silent: true }),
      );
    });
    expect(getSpy.mock.calls[0][0]).toContain('range=24h');

    await waitFor(() => {
      // Up and Down series, in that order (see Sparkline's series array).
      expect(plots.at(-1)?.data).toEqual([
        [0, 1],
        [10, 30],
        [20, 40],
      ]);
    });
  });

  it('refetches with the newly selected range', async () => {
    const getSpy = vi.spyOn(HttpUtil, 'get').mockImplementation(async (url: string) => {
      const range = new URL(url, 'http://x').searchParams.get('range') ?? '24h';
      return {
        success: true,
        msg: '',
        obj: { email: 'client@example.com', range, points: pointsFor(range) },
      };
    });

    renderWithProviders(
      <ClientTrafficHistoryModal open email="client@example.com" onClose={() => {}} />,
    );
    await waitFor(() => expect(getSpy).toHaveBeenCalled());

    chooseRangeOption('7d');

    await waitFor(() => {
      expect(getSpy.mock.calls.at(-1)?.[0]).toContain('range=7d');
    });
    await waitFor(() => {
      expect(plots.at(-1)?.data).toEqual([[0], [99], [88]]);
    });
  });
});
