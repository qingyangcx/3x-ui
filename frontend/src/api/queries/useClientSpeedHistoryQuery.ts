import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';

import { keys } from '@/api/queryKeys';
import { ClientSpeedSeriesSchema, type ClientSpeedSeries } from '@/generated/zod';
import { HttpUtil } from '@/utils';

// Bucket seconds; the server returns 60 buckets, so these are 1h, 6h, 24h and 7d windows.
export type ClientSpeedRange = 60 | 360 | 1440 | 10080;

const ClientSpeedHistorySchema = z.array(ClientSpeedSeriesSchema);

async function fetchClientSpeedHistory(bucket: ClientSpeedRange): Promise<ClientSpeedSeries[]> {
  const msg = await HttpUtil.get<unknown>(
    `/panel/api/server/clientSpeedHistory/${bucket}`,
    undefined,
    { silent: true },
  );
  if (!msg?.success) {
    throw new Error(msg?.msg || 'Failed to load the client speed history');
  }
  return ClientSpeedHistorySchema.parse(msg.obj ?? []);
}

// Refreshes once per bucket, capped at a minute like the overview's ranged charts.
export function useClientSpeedHistoryQuery(bucket: ClientSpeedRange) {
  return useQuery({
    queryKey: keys.server.clientSpeedHistory(bucket),
    queryFn: () => fetchClientSpeedHistory(bucket),
    refetchInterval: Math.min(60_000, bucket * 1000),
  });
}
