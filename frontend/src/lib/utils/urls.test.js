import { describe, expect, it } from 'vitest';
import { legacyRequestTypePrefill, portalRequestTypeUrl } from './urls.js';

describe('portal request-type URLs (WI-2334)', () => {
  it('builds the canonical form path both presentations route', () => {
    expect(portalRequestTypeUrl('support', 17)).toBe('/portal/support/request/17');
  });

  it('preserves prefill values when translating a legacy link', () => {
    expect(
      legacyRequestTypePrefill({
        'request-type': '17',
        'prefill.42': '9',
        'prefill.7.label': 'Device',
      })
    ).toBe('?prefill.42=9&prefill.7.label=Device');
  });

  it('drops the legacy request-type and unrelated params', () => {
    expect(legacyRequestTypePrefill({ 'request-type': '17', view: 'requests' })).toBe('');
    expect(legacyRequestTypePrefill(undefined)).toBe('');
  });
});
