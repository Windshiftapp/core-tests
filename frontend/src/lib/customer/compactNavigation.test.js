import { describe, expect, it } from 'vitest';
import { compactModules, compactTarget } from './compactNavigation.js';

const experience = (overrides = {}) => ({
  slug: 'help',
  modules: ['boards', 'requests', 'forms', 'knowledge-base', 'drafts', 'profile'],
  boards: [{ id: 'first', label: 'Roadmap' }],
  navigation: [],
  default_module: '',
  authenticated: false,
  ...overrides,
});
const root = { path: '/portal/help', params: {}, query: {} };

describe('Compact navigation', () => {
  it('orders accessible modules and omits private secondary entries before sign-in', () => {
    const value = experience({ navigation: ['requests', 'board:first'] });
    expect(compactModules(value).map((item) => item.id)).toEqual([
      'requests',
      'board:first',
      'forms',
      'knowledge-base',
    ]);
  });
  it('falls back in navigation order instead of redirecting to a hidden default board', () => {
    const value = experience({
      boards: [],
      default_module: 'board:hidden',
      navigation: ['requests'],
    });
    expect(compactTarget(value, root, compactModules(value))).toEqual({ kind: 'requests' });
  });
  it('lands directly in a configured form or article', () => {
    for (const [key, result] of [
      ['form:17', { kind: 'forms', formId: 17 }],
      ['article:23', { kind: 'knowledge-base', articleId: 23 }],
    ]) {
      const value = experience({ default_module: key });
      expect(compactTarget(value, root, compactModules(value))).toEqual(result);
    }
  });
  it('retains explicit forbidden board/article/form targets for the denial and sign-in flow', () => {
    const value = experience({ boards: [], modules: ['requests'] });
    for (const [params, result] of [
      [{ placementId: 'hidden' }, { kind: 'board:hidden' }],
      [{ pageId: '23' }, { kind: 'knowledge-base', articleId: 23 }],
      [{ requestTypeId: '17' }, { kind: 'forms', formId: 17 }],
    ]) {
      expect(compactTarget(value, { ...root, params }, compactModules(value))).toEqual(result);
    }
  });
  it('does not lose legacy draft/request/approval deep links', () => {
    const value = experience();
    for (const view of ['requests', 'drafts', 'approvals'])
      expect(
        compactTarget(value, { ...root, query: { view, id: '18' } }, compactModules(value)).kind
      ).toBe(view);
  });
  it('opens the form for a legacy hub ?request-type= link', () => {
    const value = experience();
    expect(
      compactTarget(value, { ...root, query: { 'request-type': '17' } }, compactModules(value))
    ).toEqual({ kind: 'forms', formId: 17 });
  });
  it('builds a canonical form URL that both presentations route', async () => {
    const { portalRequestTypeUrl } = await import('../utils/urls.js');
    expect(portalRequestTypeUrl('help', 17)).toBe('/portal/help/request/17');
  });
  it('offers a neutral empty state and never shows disabled boards', () => {
    const value = experience({ modules: [] });
    expect(compactModules(value)).toEqual([]);
    expect(compactTarget(value, root, []).kind).toBeUndefined();
  });
  it.each(['kb-support', 'kb', 'profile'])('does not interpret the slug %s as a module', (slug) => {
    const value = experience({ slug, default_module: 'requests' });
    const modules = compactModules(value);
    const path = `/portal/${slug}`;
    expect(compactTarget(value, { ...root, path }, modules)).toEqual({ kind: 'requests' });
    expect(
      compactTarget(value, { path: `${path}/request/17`, params: { requestTypeId: '17' } }, modules)
    ).toEqual({ kind: 'forms', formId: 17 });
    expect(compactTarget(value, { path, query: { module: 'forms' } }, modules)).toEqual({
      kind: 'forms',
    });
    expect(compactTarget(value, { path: `${path}/kb` }, modules)).toEqual({
      kind: 'knowledge-base',
    });
    expect(compactTarget(value, { path: `${path}/profile` }, modules)).toEqual({ kind: 'profile' });
  });
});
