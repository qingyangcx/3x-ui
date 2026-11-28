import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import type { MessageInstance } from 'antd/es/message/interface';

import ClientInfoModal from '@/pages/clients/ClientInfoModal';
import type { ClientRecord } from '@/hooks/useClients';
import { HttpUtil } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { renderWithProviders } from './test-utils';

const BACKEND_REFUSAL =
  "This client's email field is not an email address, so the subscription cannot be mailed (client email is not a mail address)";

// The component setup stubs HttpUtil; the real one must run so its toast does.
beforeAll(() => {
  vi.mocked(HttpUtil.get).mockRestore();
  vi.mocked(HttpUtil.post).mockRestore();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function stubPanel(sendSubReply: { success: boolean; msg: string }) {
  const posted: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      let body: unknown = { success: true, msg: '', obj: [] };
      if (url.endsWith('/csrf-token')) body = { success: true, obj: 'csrf' };
      else if (init?.method === 'POST') posted.push(url);
      if (url.includes('/clients/sendSub/')) body = sendSubReply;
      return new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }),
  );
  return posted;
}

const client = {
  id: 'c1',
  email: 'windows nanjing',
  subId: 'sub-a',
  enable: true,
  inboundIds: [],
} as unknown as ClientRecord;

describe('ClientInfoModal send subscription by email', () => {
  it("posts to the client's sendSub route and shows the backend's refusal", async () => {
    const toast = { error: vi.fn(), success: vi.fn() };
    setMessageInstance(toast as unknown as MessageInstance);
    const posted = stubPanel({ success: false, msg: BACKEND_REFUSAL });
    renderWithProviders(
      <ClientInfoModal
        open
        client={client}
        inboundsById={{}}
        isOnline={false}
        subSettings={{
          enable: true,
          subURI: 'https://panel.example/sub/',
          subJsonURI: '',
          subJsonEnable: false,
          subClashURI: '',
          subClashEnable: false,
        }}
        onOpenChange={() => {}}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Send subscription by email/ }));

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(BACKEND_REFUSAL));
    expect(posted).toContain('/panel/api/clients/sendSub/windows%20nanjing');
  });
});
