import type { Page } from '@playwright/test';
import {
  createCollectionViaAPI,
  createIterationViaAPI,
  createWorkspaceViaAPI,
  listIterationTypesViaAPI,
} from '../fixtures/api-helpers';
import { externalPath } from '../fixtures/context-path';
import { expect, test } from '../fixtures/errors';
import { generateWorkspace } from '../fixtures/test-data';

async function seedHistory(page: Page, paths: string[]) {
  // Seed addresses only; real Back/Forward events drive the mounted router.
  await page.evaluate((entries) => {
    for (const entry of entries) history.pushState({}, '', entry);
  }, paths.map(externalPath));
}

test('a denied destination tool never retains outgoing rows', async ({
  page,
  request,
  allowConsoleError,
}, testInfo) => {
  allowConsoleError(/Failed to load iterations/);
  allowConsoleError(/Failed to load resource.*403/);
  const workspaces = [];
  try {
    const types = await listIterationTypesViaAPI(request);
    for (const label of ['A', 'B'])
      workspaces.push(
        await createWorkspaceViaAPI(
          request,
          generateWorkspace(`denied-${label}-${testInfo.testId.slice(-6)}`)
        )
      );
    const iteration = await createIterationViaAPI(request, {
      name: `Outgoing ${workspaces[0].id}`,
      workspace_id: workspaces[0].id,
      type_id: types[0].id,
      start_date: '2030-01-01',
      end_date: '2030-01-14',
    });
    const path = (index: number) => `/workspaces/${workspaces[index].id}/iterations`;
    await page.route(new RegExp(`/api/v2/workspaces/${workspaces[1].id}/iterations\\?`), (route) =>
      route.fulfill({
        status: 403,
        json: { error: { code: 'forbidden', message: 'Access denied' } },
      })
    );
    await page.goto(path(0));
    await expect(page.getByTestId(`iteration-name-${iteration.id}`)).toHaveText(iteration.name);
    await seedHistory(page, [path(1), path(0)]);
    await page.goBack();
    await expect(page.getByTestId('workspace-breadcrumb-current')).toHaveText(workspaces[1].name);
    await expect(page.getByTestId('iterations-view')).toBeVisible();
    await expect(page.getByTestId(`iteration-name-${iteration.id}`)).toHaveCount(0);
  } finally {
    await page.unrouteAll({ behavior: 'wait' });
    for (const workspace of workspaces) {
      const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
      expect(response.status()).toBe(204);
    }
  }
});

test('collection overview remounts mount-only coverage widgets when the collection picker changes (WI-817)', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`coverage-reset-${testInfo.testId.slice(-6)}`)
  );
  try {
    const collections = [];
    for (const label of ['A', 'B'])
      collections.push(
        await createCollectionViaAPI(request, {
          name: `Coverage ${label} ${workspace.id}`,
          workspace_id: workspace.id,
          ql_query: '',
        })
      );
    const layout = await request.put(`/api/workspaces/${workspace.id}/homepage/layout`, {
      data: {
        sections: [
          { id: 'coverage-section', title: 'Coverage', display_order: 0, widget_ids: ['coverage'] },
        ],
        widgets: [
          {
            id: 'coverage',
            type: 'test-coverage',
            section_id: 'coverage-section',
            position: 0,
            width: 1,
            config: {},
          },
        ],
      },
    });
    expect(layout.ok()).toBe(true);
    await page.route(/\/api\/v2\/collections\/\d+\/test-coverage\/summary$/, async (route) => {
      const covered = route.request().url().includes(`/collections/${collections[0].id}/`) ? 10 : 0;
      await route.fulfill({
        json: {
          data: { total: 10, covered, not_covered: 10 - covered, coverage_rate: covered * 10 },
        },
      });
    });
    await page.goto(`/workspaces/${workspace.id}/collections/${collections[0].id}/overview`);
    await expect(page.getByTestId('test-coverage-rate')).toHaveText('100%');
    await page.getByTestId('workspace-collection-select').click();
    await page.getByTestId(`workspace-collection-option-${collections[1].id}`).click();
    await expect(page.getByTestId('test-coverage-rate')).toHaveText('0%');
    await page.getByTestId('workspace-collection-select').click();
    await page.getByTestId(`workspace-collection-option-${collections[0].id}`).click();
    await expect(page.getByTestId('test-coverage-rate')).toHaveText('100%');
  } finally {
    await page.unrouteAll({ behavior: 'wait' });
    const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
    expect(response.status()).toBe(204);
  }
});

test('same-tool A-B-A navigation remounts rows and keeps click targets in the destination', async ({
  page,
  request,
}, testInfo) => {
  const workspaces = [];
  try {
    const types = await listIterationTypesViaAPI(request);
    const rows = [];
    for (const label of ['A', 'B']) {
      const workspace = await createWorkspaceViaAPI(
        request,
        generateWorkspace(`reset-${label}-${testInfo.testId.slice(-6)}`)
      );
      workspaces.push(workspace);
      rows.push(
        await createIterationViaAPI(request, {
          name: `Reset ${label} ${workspace.id}`,
          workspace_id: workspace.id,
          type_id: types[0].id,
          start_date: '2030-01-01',
          end_date: '2030-01-14',
        })
      );
    }
    const path = (index: number) => `/workspaces/${workspaces[index].id}/iterations`;
    await page.goto(path(0));
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toHaveText(rows[0].name);
    await seedHistory(page, [path(1), path(0)]);

    await page.goBack();
    await expect(page.getByTestId(`iteration-name-${rows[1].id}`)).toHaveText(rows[1].name);
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toHaveCount(0);
    await page.goForward();
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toHaveText(rows[0].name);
    await expect(page.getByTestId(`iteration-name-${rows[1].id}`)).toHaveCount(0);
    await page.getByTestId(`iteration-name-${rows[0].id}`).click();
    await expect(page).toHaveURL(
      new RegExp(`/iterations/${rows[0].id}\\?workspaceId=${workspaces[0].id}$`)
    );
  } finally {
    for (const workspace of workspaces) {
      const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
      expect(response.status()).toBe(204);
    }
  }
});

test('a delayed outgoing tool read cannot restore its rows after returning to A', async ({
  page,
  request,
  allowConsoleError,
}, testInfo) => {
  allowConsoleError(/net::ERR_ABORTED/);
  const workspaces = [];
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let started = () => {};
  const requested = new Promise<void>((resolve) => {
    started = resolve;
  });
  try {
    const types = await listIterationTypesViaAPI(request);
    const rows = [];
    for (const label of ['A', 'B']) {
      const workspace = await createWorkspaceViaAPI(
        request,
        generateWorkspace(`delayed-${label}-${testInfo.testId.slice(-6)}`)
      );
      workspaces.push(workspace);
      rows.push(
        await createIterationViaAPI(request, {
          name: `Delayed ${label} ${workspace.id}`,
          workspace_id: workspace.id,
          type_id: types[0].id,
          start_date: '2030-01-01',
          end_date: '2030-01-14',
        })
      );
    }
    const path = (index: number) => `/workspaces/${workspaces[index].id}/iterations`;
    const pattern = new RegExp(`/api/v2/workspaces/${workspaces[1].id}/iterations\\?`);
    await page.route(pattern, async (route) => {
      const response = await route.fetch();
      started();
      await held;
      await route.fulfill({ response });
    });
    await page.goto(path(0));
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toBeVisible();
    await seedHistory(page, [path(1), path(0)]);
    await page.goBack();
    await requested;
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toHaveCount(0);
    await page.goForward();
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toHaveText(rows[0].name);
    release();
    await page.unrouteAll({ behavior: 'wait' });
    await expect(page.getByTestId(`iteration-name-${rows[1].id}`)).toHaveCount(0);
    await expect(page.getByTestId(`iteration-name-${rows[0].id}`)).toHaveText(rows[0].name);
  } finally {
    release();
    await page.unrouteAll({ behavior: 'wait' });
    for (const workspace of workspaces) {
      const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
      expect(response.status()).toBe(204);
    }
  }
});
