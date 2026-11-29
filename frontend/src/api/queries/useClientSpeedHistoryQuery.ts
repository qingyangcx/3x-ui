import { useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import { ClientSpeedHistorySchema, type ClientSpeedHistory } from '@/generated/zod';
import { HttpUtil } from '@/utils';

export type ClientSpeedRange = '1h' | '6h' | '24h' | '7d';

async function fetchClientSpeedHistory(range: ClientSpeedRange): Promise<ClientSpeedHistory> {
  const msg = await HttpUtil.get<unknown>(
    `/panel/api/server/clientSpeedHistory/${range}`,
    undefined,
    { silent: true },
  );
  if (!msg?.success) {
    throw new Error(msg?.msg || 'Failed to load the client speed history');
  }
  return ClientSpeedHistorySchema.parse(msg.obj);
}

// Refreshes once per slot, capped at a minute like the overview's ranged charts.
export function useClientSpeedHistoryQuery(range: ClientSpeedRange) {
  return useQuery({
    queryKey: keys.server.clientSpeedHistory(range),
    queryFn: () => fetchClientSpeedHistory(range),
    refetchInterval: (query) => Math.min(60_000, (query.state.data?.step ?? 10) * 1000),
  });
}
