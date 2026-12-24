import {
  createCollectionViaAPI,
  createItemViaAPI,
  createWorkspaceViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';
import { generateWorkspace } from '../fixtures/test-data';

test('overview charts show complete scoped counts and refresh on collection picker changes', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`chart-${testInfo.testId.slice(-6)}`)
  );
  try {
    const first = await createItemViaAPI(request, workspace.id, { title: 'Included' });
    await createItemViaAPI(request, workspace.id, { title: 'Included' });
    await createItemViaAPI(request, workspace.id, { title: 'Other' });
    const catalog = await request.get(`/api/v2/workspaces/${workspace.id}/statuses`);
    const statuses = (await catalog.json()).data;
    const done = statuses.find((status) => status.name === 'Done');
    const transition = await request.post(`/api/v2/items/${first.id}/transition`, {
      data: { to_status_id: done.id },
    });
    expect(transition.ok()).toBe(true);
    const collections = [];
    for (const title of ['Included', 'Other'])
      collections.push(
        await createCollectionViaAPI(request, {
          name: `${title} ${workspace.id}`,
          workspace_id: workspace.id,
          ql_query: `title = "${title}"`,
        })
      );
    const layout = await request.put(`/api/workspaces/${workspace.id}/homepage/layout`, {
      data: {
        sections: [
          { id: 'charts', title: 'Charts', display_order: 0, widget_ids: ['created', 'completed'] },
        ],
        widgets: [
          {
            id: 'created',
            type: 'created-chart',
            section_id: 'charts',
            position: 0,
            width: 1,
            config: {},
          },
          {
            id: 'completed',
            type: 'completion-chart',
            section_id: 'charts',
            position: 1,
            width: 2,
            config: {},
          },
        ],
      },
    });
    expect(layout.ok()).toBe(true);
    const chartRequests: string[] = [];
    const itemDownloads: string[] = [];
    page.on('request', (request) => {
      if (request.url().includes('/overview-charts?')) chartRequests.push(request.url());
      if (/\/api\/v2\/items\?/.test(request.url())) itemDownloads.push(request.url());
    });
    await page.goto(`/workspaces/${workspace.id}/overview`);
    await expect(page.getByTestId('chart-point-created-6')).toHaveAttribute('aria-label', /: 3$/);
    await expect(page.getByTestId('chart-point-completion-3')).toHaveAttribute(
      'aria-label',
      /: 1$/
    );
    expect(chartRequests).toHaveLength(1);
    expect(itemDownloads).toEqual([]);

    await page.getByTestId('workspace-collection-select').click();
    await page.getByTestId(`workspace-collection-option-${collections[0].id}`).click();
    await expect(page.getByTestId('chart-point-created-6')).toHaveAttribute('aria-label', /: 2$/);
    await expect(page.getByTestId('chart-point-completion-3')).toHaveAttribute(
      'aria-label',
      /: 1$/
    );
    await page.getByTestId('workspace-collection-select').click();
    await page.getByTestId(`workspace-collection-option-${collections[1].id}`).click();
    await expect(page.getByTestId('chart-point-created-6')).toHaveAttribute('aria-label', /: 1$/);
    await expect(page.getByTestId('chart-point-completion-3')).toHaveAttribute(
      'aria-label',
      /: 0$/
    );
    expect(chartRequests).toHaveLength(3);
    expect(itemDownloads).toEqual([]);
  } finally {
    const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
    expect(response.status()).toBe(204);
  }
});

test('overview without chart widgets makes no chart or item download request', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`no-chart-${testInfo.testId.slice(-6)}`)
  );
  try {
    const layout = await request.put(`/api/workspaces/${workspace.id}/homepage/layout`, {
      data: {
        sections: [{ id: 'empty', title: 'No chart', display_order: 0, widget_ids: [] }],
        widgets: [],
      },
    });
    expect(layout.ok()).toBe(true);
    const requests: string[] = [];
    page.on('request', (request) => {
      if (/\/overview-charts\?|\/api\/v2\/items\?/.test(request.url()))
        requests.push(request.url());
    });
    await page.goto(`/workspaces/${workspace.id}/overview`);
    await expect(page.getByTestId('workspace-section')).toHaveCount(1);
    await expect(page.getByTestId('workspace-dashboard-edit-toggle')).toBeVisible();
    expect(requests).toEqual([]);
  } finally {
    const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
    expect(response.status()).toBe(204);
  }
});
