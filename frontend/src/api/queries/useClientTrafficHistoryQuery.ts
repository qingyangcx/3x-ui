import { useQuery } from '@tanstack/react-query';

import { keys } from '@/api/queryKeys';
import {
  normalizeClientTrafficHistory,
  type ClientTrafficHistoryInfo,
} from '@/lib/clients/traffic-history';
import { HttpUtil } from '@/utils';

export type ClientTrafficHistoryRange = '24h' | '7d' | '30d' | '1y';

async function fetchClientTrafficHistory(
  email: string,
  range: ClientTrafficHistoryRange,
): Promise<ClientTrafficHistoryInfo> {
  const msg = await HttpUtil.get<unknown>(
    `/panel/api/clients/trafficHistory/${encodeURIComponent(email)}?range=${range}`,
    undefined,
    { silent: true },
  );
  if (!msg?.success || !msg.obj) {
    throw new Error(msg?.msg || 'Failed to load the traffic history');
  }
  return normalizeClientTrafficHistory(msg.obj);
}

// The traffic-history chart's fetch: runs only while the modal is open for a
// real client, and refetches when the range selector changes.
export function useClientTrafficHistoryQuery(
  email: string | undefined,
  range: ClientTrafficHistoryRange,
  enabled: boolean,
) {
  return useQuery({
    queryKey: keys.clients.trafficHistory(email ?? '', range),
    enabled: enabled && !!email,
    queryFn: () => fetchClientTrafficHistory(email as string, range),
  });
}
