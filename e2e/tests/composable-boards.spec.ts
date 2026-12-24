import { randomUUID } from 'node:crypto';
import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('Channels links a Compact board with persisted native deep links and live revoke', async ({
  page,
  request,
  browser,
}) => {
  const key = randomUUID();
  const slug = `composed-${key}`;
  const name = `Composable ${key}`;
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace(name));
  let collectionId: number | undefined;
  let alternativeId: number | undefined;
  let channelId: number | undefined;
  const customer = await browser.newContext({
    baseURL: process.env.BASE_URL || 'http://localhost:8080',
    storageState: { cookies: [], origins: [] },
  });
  try {
    await createItemViaAPI(request, workspace.id, { title: 'Visible roadmap outcome' });
    const source = await request.post('/api/v2/collections', {
      headers,
      data: {
        name,
        workspace_id: workspace.id,
        ql_query: `workspace_id = ${workspace.id}`,
        is_public: true,
        public_slug: slug,
      },
    });
    expect(source.status()).toBe(201);
    collectionId = (await source.json()).data.id;
    const publication = await (
      await request.get(`/api/v2/board-publications/${collectionId}`)
    ).json();
    const shared = await request.put(`/api/v2/board-publications/${collectionId}`, {
      headers,
      data: {
        revision: publication.data.revision,
        enabled: true,
        standalone_enabled: false,
        slug,
        milestone_swimlanes: false,
        policy: { mode: 'public', organisation_ids: [] },
      },
    });
    expect(shared.status()).toBe(200);
    const alternativeName = `Alternate ${key}`;
    const alternative = await request.post('/api/v2/collections', {
      headers,
      data: {
        name: alternativeName,
        workspace_id: workspace.id,
        ql_query: `workspace_id = ${workspace.id}`,
      },
    });
    expect(alternative.status()).toBe(201);
    alternativeId = (await alternative.json()).data.id;
    const alternativePublication = await (
      await request.get(`/api/v2/board-publications/${alternativeId}`)
    ).json();
    const alternativeShared = await request.put(`/api/v2/board-publications/${alternativeId}`, {
      headers,
      data: {
        revision: alternativePublication.data.revision,
        enabled: true,
        standalone_enabled: false,
        slug: `${slug}-alternative`,
        milestone_swimlanes: false,
        policy: { mode: 'public', organisation_ids: [] },
      },
    });
    expect(alternativeShared.status()).toBe(200);
    const createdPortal = await request.post('/api/channels', {
      headers,
      data: {
        name,
        type: 'portal',
        direction: 'inbound',
        description: 'Composable board qualification',
      },
    });
    expect(createdPortal.status()).toBe(201);
    channelId = (await createdPortal.json()).id;
    await request.put(`/api/channels/${channelId}/config`, {
      headers,
      data: {
        config: { portal_slug: slug, portal_title: name, portal_workspace_ids: [workspace.id] },
      },
    });
    const settings = (await (await request.get(`/api/v2/channels/${channelId}/experience`)).json())
      .data;
    await request.put(`/api/v2/channels/${channelId}/experience`, {
      headers,
      data: {
        ...settings,
        presentation: 'compact',
        navigation: [],
        default_module: '',
      },
    });
    await request.put(`/api/channels/${channelId}/toggle`, { headers });

    let delayCandidates = false;
    await page.route('**/board-placements/candidates*', async (route) => {
      if (delayCandidates) await new Promise((resolve) => setTimeout(resolve, 1500));
      await route.continue();
    });
    await page.goto(`/admin/channels/${channelId}/portal`);
    await expect(page.getByTestId(/^portal-board-candidate-/)).toHaveCount(0);
    await page.getByTestId('portal-board-add').click();
    await page.getByTestId('portal-board-search').fill(name);
    await expect(page.getByTestId(`portal-board-candidate-${collectionId}`)).toBeVisible();
    delayCandidates = true;
    await page.getByTestId('portal-board-search').fill(alternativeName);
    await expect(page.getByTestId(`portal-board-candidate-${collectionId}`)).toHaveCount(0);
    await expect(page.getByTestId(`portal-board-candidate-${alternativeId}`)).toHaveCount(0);
    delayCandidates = false;
    await expect(page.getByTestId(`portal-board-candidate-${alternativeId}`)).toBeVisible();
    await page.getByTestId('portal-board-search').fill(name);
    await page.getByTestId(`portal-board-candidate-${collectionId}`).click();
    await expect(page.getByTestId('portal-board-selection')).toContainText(name);
    await expect(page.getByTestId('portal-board-label')).toHaveValue(name);
    await page.getByTestId('portal-board-change').click();
    await page.getByTestId('portal-board-search').fill(alternativeName);
    await page.getByTestId(`portal-board-candidate-${alternativeId}`).click();
    await expect(page.getByTestId('portal-board-label')).toHaveValue(alternativeName);
    await page.getByTestId('portal-board-change').click();
    await page.getByTestId('portal-board-search').fill(name);
    await page.getByTestId(`portal-board-candidate-${collectionId}`).click();
    await expect(page.getByTestId('portal-board-label')).toHaveValue(name);
    await page.getByTestId('portal-board-label').fill('Roadmap');
    await page.getByTestId('portal-board-save').click();
    const placement = page.getByTestId(/^portal-board-placement-/);
    await expect(placement).toContainText('Roadmap');
    await expect(placement).toContainText(name);
    const standalone = await request.get(`/api/public/board/${slug}`);
    expect(standalone.status()).toBe(404);
    await page.reload();
    await expect(placement).toContainText('Roadmap');
    await expect(placement).toContainText(name);
    await page.getByTestId(/^portal-board-edit-/).click();
    await page.getByTestId('portal-board-label').fill('Roadmap updated');
    const updated = page.waitForResponse(
      (response) =>
        response.url().includes(`/api/v2/channels/${channelId}/board-placements/`) &&
        response.request().method() === 'PUT'
    );
    await page.getByTestId('portal-board-save').click();
    expect((await updated).ok()).toBeTruthy();
    await expect(placement).toContainText('Roadmap updated');
    await page.reload();
    await expect(placement).toContainText('Roadmap updated');
    for (const presentation of ['classic', 'compact']) {
      await page.locator('#portal-presentation').click();
      await page.locator(`#portal-presentation-option-${presentation}`).click();
      const persisted = page.waitForResponse(
        (response) =>
          response.url().endsWith(`/api/channels/${channelId}/config`) &&
          response.request().method() === 'PUT'
      );
      await page.getByTestId('channel-save').click();
      expect((await persisted).ok()).toBeTruthy();
      await page.reload();
      await expect(page.locator('#portal-presentation')).toContainText(
        presentation === 'compact' ? 'Compact' : 'Existing portal layout'
      );
      await expect(placement).toContainText('Roadmap updated');
    }

    const publicPage = await customer.newPage();
    const unnecessaryRequests: string[] = [];
    publicPage.on('request', (req) => {
      if (
        /\/(request-types|my-requests|approvals|knowledge-base|asset-reports)(?:[/?]|$)/.test(
          new URL(req.url()).pathname
        )
      )
        unnecessaryRequests.push(req.url());
    });
    await publicPage.goto(`/portal/${slug}`);
    await expect(publicPage.getByTestId('public-board-page')).toHaveAttribute('data-ready', 'true');
    await expect(publicPage.getByTestId('public-board-card-title')).toHaveText(
      'Visible roadmap outcome'
    );
    await expect(publicPage.getByTestId('customer-header')).toHaveCount(1);
    await expect(publicPage.getByTestId('customer-module-navigation')).toBeVisible();
    await expect(publicPage.getByTestId('customer-module-requests')).toBeVisible();
    expect(unnecessaryRequests).toEqual([]);
    await publicPage.getByTestId('public-board-card').focus();
    await publicPage.keyboard.press('Enter');
    await expect(publicPage.getByTestId('public-board-item-detail')).toContainText(
      'Visible roadmap outcome'
    );
    await expect(publicPage).toHaveURL(/\/boards\/[^/]+\/items\//);
    await publicPage.reload();
    await expect(publicPage.getByTestId('public-board-item-detail')).toContainText(
      'Visible roadmap outcome'
    );
    await publicPage.getByTestId('modal-header-close').click();
    await publicPage.setViewportSize({ width: 390, height: 844 });
    await expect(publicPage.getByTestId('public-board-card')).toBeVisible();
    expect(
      await publicPage.evaluate(() => document.documentElement.scrollWidth)
    ).toBeLessThanOrEqual(390);

    await page.goto('/admin/channels/type/public-boards');
    await page.getByTestId('public-boards-search').fill(name);
    await page.getByTestId(`public-board-actions-${collectionId}`).click();
    await page.getByTestId('public-board-revoke').click();
    await page.locator('#confirm-reason-input').fill('Browser qualification revoke');
    await page.getByTestId('reason-dialog-confirm').click();
    await expect(page.getByTestId(`public-board-row-${collectionId}`)).toContainText('Revoked');
    await page.getByTestId(`public-board-actions-${collectionId}`).click();
    await expect(page.getByTestId('public-board-allow-republish')).toBeVisible();
    await page.keyboard.press('Escape');
    await publicPage.reload();
    await expect(publicPage.getByTestId('public-board-not-found')).toBeVisible();
    await page.goto(`/admin/channels/${channelId}/portal`);
    await page.getByTestId(/^portal-board-remove-/).click();
    await expect(page.getByTestId(/^portal-board-placement-/)).toHaveCount(0);
    await page.reload();
    await expect(page.getByTestId(/^portal-board-placement-/)).toHaveCount(0);
    await page.goto('/admin/channels/type/public-boards');
    await page.getByTestId('public-boards-search').fill(name);
    await expect(page.getByTestId(`public-board-row-${collectionId}`)).toContainText('Revoked');
  } finally {
    await customer.close();
    if (channelId) await request.delete(`/api/channels/${channelId}`, { headers });
    if (collectionId) await request.delete(`/api/v2/collections/${collectionId}`, { headers });
    if (alternativeId) await request.delete(`/api/v2/collections/${alternativeId}`, { headers });
    await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
  }
});
