import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Card, Empty, Select, theme } from 'antd';

import { SizeFormatter } from '@/utils';
import { Sparkline } from '@/components/viz';
import {
  useClientSpeedHistoryQuery,
  type ClientSpeedRange,
} from '@/api/queries/useClientSpeedHistoryQuery';
import { peak, rangedLabels } from './useOverviewHistory';
import { alignClientSpeedSeries } from './clientSpeedSeries';

const RANGE_OPTIONS: { value: ClientSpeedRange; label: string }[] = [
  { value: 60, label: '1h' },
  { value: 360, label: '6h' },
  { value: 1440, label: '24h' },
  { value: 10080, label: '7d' },
];

interface ClientSpeedCardProps {
  isMobile: boolean;
}

export default function ClientSpeedCard({ isMobile }: ClientSpeedCardProps) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const [range, setRange] = useState<ClientSpeedRange>(60);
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
  const aligned = useMemo(() => alignClientSpeedSeries(data ?? []), [data]);
  const series = useMemo(
    () =>
      aligned.lines.map((line, i) => ({
        data: line.down,
        name: line.email,
        color: palette[i % palette.length],
      })),
    [aligned, palette],
  );
  const labels = useMemo(() => rangedLabels(aligned.times), [aligned.times]);
  const windowPeak = useMemo(() => Math.max(0, ...series.map((s) => peak(s.data))), [series]);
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
          {series.map((s) => (
            <div key={s.name} className="ov-legend-label">
              <span className="ov-swatch" style={{ background: s.color }} />
              <bdi>{s.name}</bdi>
              <span className="ov-legend-num">
                {SizeFormatter.speedFormat(s.data[s.data.length - 1] ?? 0)}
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
            labels={labels}
            height={height}
            strokeWidth={1.75}
            fillOpacity={0.12}
            showTooltip
            showLegend={false}
            valueMax={null}
            yFormatter={SizeFormatter.speedFormat}
          />
        )}
      </div>
    </Card>
  );
}
