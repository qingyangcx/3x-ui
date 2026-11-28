import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Modal, Select, Spin, Typography } from 'antd';

import {
  useClientTrafficHistoryQuery,
  type ClientTrafficHistoryRange,
} from '@/api/queries/useClientTrafficHistoryQuery';
import { toTrafficHistorySeries } from '@/lib/clients/traffic-history';
import { Sparkline } from '@/components/viz';
import { SizeFormatter } from '@/utils';
import './ClientTrafficHistoryModal.css';

interface ClientTrafficHistoryModalProps {
  open: boolean;
  email?: string;
  zIndex?: number;
  onClose: () => void;
}

const RANGE_OPTIONS: { value: ClientTrafficHistoryRange; label: string }[] = [
  { value: '24h', label: '24h' },
  { value: '7d', label: '7d' },
  { value: '30d', label: '30d' },
  { value: '1y', label: '1y' },
];

// 30d/1y buckets are daily (a bare date reads clearer); 24h/7d buckets carry
// a time of day, with the date added at 7d so a week of points stays legible.
function formatBucketLabel(t: number, range: ClientTrafficHistoryRange): string {
  const d = new Date(t * 1000);
  const MM = String(d.getMonth() + 1).padStart(2, '0');
  const DD = String(d.getDate()).padStart(2, '0');
  if (range === '30d' || range === '1y') return `${MM}-${DD}`;
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return range === '7d' ? `${MM}-${DD} ${hh}:${mm}` : `${hh}:${mm}`;
}

const formatBytesPerBucket = (v: number) => SizeFormatter.sizeFormat(Math.max(0, Number(v) || 0));

export default function ClientTrafficHistoryModal({
  open,
  email,
  zIndex,
  onClose,
}: ClientTrafficHistoryModalProps) {
  const { t } = useTranslation();
  const [range, setRange] = useState<ClientTrafficHistoryRange>('24h');
  const { data: history, isFetching, isError } = useClientTrafficHistoryQuery(email, range, open);

  const series = toTrafficHistorySeries(history?.points ?? [], (ts) =>
    formatBucketLabel(ts, range),
  );

  return (
    <Modal
      open={open}
      title={
        <div className="traffic-history-modal-title">
          <span>
            {t('pages.clients.trafficHistory')}
            {email ? ` — ${email}` : ''}
          </span>
          <Select<ClientTrafficHistoryRange>
            aria-label={t('pages.clients.trafficHistoryRange')}
            value={range}
            size="small"
            className="traffic-history-range-select"
            onChange={setRange}
            options={RANGE_OPTIONS}
          />
        </div>
      }
      width={720}
      zIndex={zIndex}
      onCancel={onClose}
      footer={null}
      destroyOnHidden
    >
      {isFetching ? (
        <div style={{ padding: 48, textAlign: 'center' }}>
          <Spin />
        </div>
      ) : isError ? (
        <Typography.Text type="secondary">{t('pages.clients.trafficHistoryError')}</Typography.Text>
      ) : (
        <div className="traffic-history-chart-wrap">
          <Sparkline
            data={series.up}
            data2={series.down}
            labels={series.labels}
            height={240}
            stroke="#1890ff"
            stroke2="#fa8c16"
            name1={t('pages.clients.upload')}
            name2={t('pages.clients.download')}
            showGrid
            showAxes
            tickCountX={5}
            maxPoints={series.up.length || 1}
            fillOpacity={0.18}
            markerRadius={2.6}
            showTooltip
            valueMin={0}
            valueMax={null}
            yFormatter={formatBytesPerBucket}
          />
        </div>
      )}
    </Modal>
  );
}
