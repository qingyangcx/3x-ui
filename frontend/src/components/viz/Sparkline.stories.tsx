import type { Meta, StoryObj } from '@storybook/react-vite';

import Sparkline from './Sparkline';

const wave = Array.from(
  { length: 48 },
  (_, i) => 45 + Math.round(28 * Math.sin(i / 4) + (i % 5) * 3),
);
const inverse = wave.map((v) => Math.max(0, 100 - v));

const meta = {
  title: 'Viz/Sparkline',
  component: Sparkline,
  tags: ['autodocs'],
  parameters: {
    layout: 'padded',
    docs: {
      description: {
        component:
          'Compact canvas line chart (uPlot) for CPU, memory, and traffic trends. Supports up to three series via data/data2/data3 or any number via series, optional axes/grid, a hover tooltip, min/max markers, reference lines, and light/dark theming.',
      },
    },
  },
  argTypes: {
    data: { description: 'Primary series values, oldest to newest.' },
    data2: { description: 'Optional second series (e.g. download vs upload).' },
    data3: { description: 'Optional third series.' },
    series: {
      description:
        'Any number of { data, name, color } lines (e.g. one per client); replaces data/data2/data3 and their names and strokes.',
    },
    height: { description: 'Chart height in pixels.' },
    name1: { description: 'Legend/tooltip label for the primary series.' },
    name2: { description: 'Legend/tooltip label for the second series.' },
    showAxes: { description: 'Render x/y axes and tick labels.' },
    showGrid: { description: 'Draw horizontal grid lines.' },
    showTooltip: { description: 'Show a value tooltip on hover.' },
    tooltipHideZero: {
      description:
        'Leave lines whose value is exactly 0 out of the hover tooltip; the point label stays even when every line is 0.',
    },
    extrema: { description: 'Highlight the min and max points (single-series only).' },
    smooth: { description: 'Draw spline curves (default) or straight segments between points.' },
    spanGaps: {
      description:
        'Bridge null values with a line (default), or break the line there so missing data reads as a gap. A sample with no neighbour gets a dot.',
    },
  },
} satisfies Meta<typeof Sparkline>;

export default meta;

type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { data: wave, height: 80 },
};

export const AxesAndGrid: Story = {
  args: { data: wave, height: 140, showAxes: true, showGrid: true, name1: 'CPU' },
};

export const Extrema: Story = {
  args: { data: wave, height: 140, name1: 'CPU', extrema: { show: true } },
};

export const MultiSeriesTooltip: Story = {
  args: {
    data: wave,
    data2: inverse,
    name1: 'Upload',
    name2: 'Download',
    height: 140,
    showTooltip: true,
    showAxes: true,
  },
};

export const ManySeries: Story = {
  args: {
    series: [
      { data: wave, name: 'alice' },
      { data: inverse, name: 'bob' },
      { data: wave.map((v) => v / 2), name: 'carol' },
      { data: inverse.map((v) => v / 3), name: 'dave', color: '#fa8c16' },
    ],
    height: 140,
    valueMax: null,
    showTooltip: true,
    showAxes: true,
  },
};

export const GapsAndLonePoints: Story = {
  args: {
    series: [
      { data: wave.map((v, i) => (i < 10 || (i > 25 && i < 32) ? null : v)), name: 'alice' },
      { data: wave.map((v, i) => (i === 40 ? v : null)), name: 'bob' },
    ],
    height: 140,
    valueMax: null,
    smooth: false,
    spanGaps: false,
    showTooltip: true,
  },
};
