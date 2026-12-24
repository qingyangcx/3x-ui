import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Card, Empty, Select, theme } from 'antd';

import type { ClientSpeedHistory } from '@/generated/zod';
import { SizeFormatter } from '@/utils';
import { Sparkline } from '@/components/viz';
import {
  useClientSpeedHistoryQuery,
  type ClientSpeedRange,
} from '@/api/queries/useClientSpeedHistoryQuery';
import { clientSpeedLines } from './clientSpeedSeries';

const RANGE_OPTIONS: { value: ClientSpeedRange; label: string }[] = [
  { value: '1h', label: '1h' },
  { value: '6h', label: '6h' },
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
];

const EMPTY_HISTORY: ClientSpeedHistory = { start: 0, step: 60, count: 0, series: [] };

interface ClientSpeedCardProps {
  isMobile: boolean;
}

export default function ClientSpeedCard({ isMobile }: ClientSpeedCardProps) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const [range, setRange] = useState<ClientSpeedRange>('24h');
  const { data } = useClientSpeedHistoryQuery(range);

  const palette = useMemo(
    () => [
      token.colorPrimary,
      token.purple,
      token.orange,
      token.cyan,
      token.magenta,
      token.gold,
      token.geekblue,
      token.lime,
      token.volcano,
      token.green,
    ],
    [token],
  );
  const chart = useMemo(() => clientSpeedLines(data ?? EMPTY_HISTORY), [data]);
  const series = useMemo(
    () =>
      chart.lines.map((line, i) => ({
        data: line.down,
        name: line.name,
        color: palette[i % palette.length],
      })),
    [chart, palette],
  );
  const windowPeak = Math.max(0, ...chart.lines.map((line) => line.peak));
  const height = isMobile ? 140 : 186;

  return (
    <Card hoverable className="ov-wide-card" styles={{ body: { padding: 0 } }}>
      <div className="ov-wide-head">
        <div>
          <div className="ov-kicker">{t('pages.index.clientSpeed')}</div>
          <div className="ov-sub">
            {`${t('pages.index.clientSpeedSub')} · ${t('pages.index.peak')} ${SizeFormatter.speedFormat(windowPeak)}`}
          </div>
        </div>
        <div className="ov-wide-legend ov-client-legend">
          {series.map((s, i) => (
            <div
              key={chart.lines[i].email}
              className="ov-legend-label"
              title={chart.lines[i].email}
            >
              <span className="ov-swatch" style={{ background: s.color }} />
              <bdi>{s.name}</bdi>
              <span className="ov-legend-num">
                {SizeFormatter.speedFormat(chart.lines[i].latest)}
              </span>
            </div>
          ))}
        </div>
      </div>

      <div className="ov-range-toolbar">
        <Select
          aria-label={t('pages.index.timeRange')}
          className="ov-range-select"
          size="small"
          value={range}
          options={RANGE_OPTIONS}
          onChange={setRange}
        />
      </div>
      <div className="ov-wide-chart">
        {series.length === 0 ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={t('noData')}
            style={{ height, margin: 0, paddingTop: height / 4 }}
          />
        ) : (
          <Sparkline
            series={series}
            labels={chart.labels}
            maxPoints={chart.labels.length}
            smooth={false}
            spanGaps={false}
            height={height}
            strokeWidth={1.75}
            fillOpacity={0.12}
            showTooltip
            tooltipHideZero
            showLegend={false}
            valueMax={null}
            yFormatter={SizeFormatter.speedFormat}
          />
        )}
      </div>
    </Card>
  );
}
