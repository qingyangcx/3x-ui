import { fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import EmailTab from '@/pages/settings/EmailTab';
import { AllSetting } from '@/models/setting';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

afterEach(() => {
  vi.restoreAllMocks();
});

function renderTab() {
  renderWithProviders(<EmailTab allSetting={new AllSetting()} updateSetting={() => {}} />);
}

describe('EmailTab send test email', () => {
  it('sends the typed recipient and shows the failing stage with a translated reason', async () => {
    const post = vi
      .spyOn(HttpUtil, 'post')
      .mockResolvedValue(new Msg(false, 'smtpErrorAuth', { stage: 'auth' }));
    renderTab();

    fireEvent.change(screen.getByRole('textbox', { name: /Test recipient/ }), {
      target: { value: ' ops@example.com ' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Send Test Email/ }));

    expect(
      await screen.findByText('Authentication failed — check username and password'),
    ).toBeTruthy();
    expect(screen.getByText('Authentication:')).toBeTruthy();
    expect(post).toHaveBeenCalledWith(
      '/panel/api/setting/testSmtp',
      { to: 'ops@example.com' },
      { silent: true },
    );
  });
});
