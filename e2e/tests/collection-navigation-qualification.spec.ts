import {
  createCollectionViaAPI,
  createItemViaAPI,
  createItemsViaAPI,
  createWorkspaceViaAPI,
  listItemTypesViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';
import { generateWorkspace } from '../fixtures/test-data';

test('Tree, Map and Roadmap switch to an unrestricted paged List', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`levels-${testInfo.testId.slice(-6)}`)
  );
  try {
    const types = await listItemTypesViaAPI(request);
    const epic = types.find((type) => type.builtin_key === 'epic');
    const story = types.find((type) => type.builtin_key === 'story');
    const rows = [];
    for (let i = 0; i < 55; i++)
      rows.push(
        await createItemViaAPI(request, workspace.id, {
          title: `Level ${i}`,
          item_type_id: i === 0 ? epic.id : story.id,
        })
      );
    const collection = await createCollectionViaAPI(request, {
      name: 'All levels',
      workspace_id: workspace.id,
      ql_query: `workspace = "${workspace.key}"`,
    });
    for (const source of ['tree', 'map', 'roadmap']) {
      await page.goto(`/workspaces/${workspace.id}/collections/${collection.id}/${source}`);
      await expect(page.getByTestId(`${source}-view`)).toBeVisible();
      const freshList = page.waitForRequest((req) => {
        const url = new URL(req.url());
        return (
          url.pathname.endsWith('/api/v2/items') &&
          url.searchParams.get('page_size') === '50' &&
          !url.searchParams.has('level')
        );
      });
      await page.getByTestId('workspace-nav-list').click();
      await freshList;
      await expect(page.getByTestId(`workspace-item-row-${rows[0].id}`)).toBeVisible();
      await expect(page.getByTestId(`workspace-item-row-${rows[1].id}`)).toBeVisible();
      await page.getByTestId('pagination-next').click();
      await expect(page.getByTestId(`workspace-item-row-${rows[54].id}`)).toBeVisible();
    }
  } finally {
    await page.goto('/');
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});

test('replacement searches cancel outgoing requests and show only the latest rows', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`search-${testInfo.testId.slice(-6)}`)
  );
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let started = () => {};
  const requested = new Promise<void>((resolve) => {
    started = resolve;
  });
  try {
    const outgoing = await createItemViaAPI(request, workspace.id, { title: 'Outgoing match' });
    const latest = await createItemViaAPI(request, workspace.id, { title: 'Latest match' });
    let cancelled = 0;
    page.on('requestfailed', (req) => {
      if (new URL(req.url()).searchParams.get('search') === 'Outgoing') cancelled++;
    });
    await page.route(/\/api\/v2\/items\?/, async (route) => {
      if (new URL(route.request().url()).searchParams.get('search') !== 'Outgoing')
        return route.continue();
      const response = await route.fetch();
      started();
      await held;
      await route.fulfill({ response });
    });
    await page.goto(`/workspaces/${workspace.id}/list`);
    await expect(page.getByTestId(`workspace-item-row-${outgoing.id}`)).toBeVisible();
    await page.getByTestId('list-search-input').fill('Outgoing');
    await requested;
    await page.getByTestId('list-search-input').fill('Latest');
    await expect(page.getByTestId(`workspace-item-row-${latest.id}`)).toBeVisible();
    await expect(page.getByTestId(`workspace-item-row-${outgoing.id}`)).toHaveCount(0);
    release();
    await expect.poll(() => cancelled).toBe(1);
    await expect(page.getByTestId('list-search-error')).toHaveCount(0);
    testInfo.annotations.push({
      type: 'measurement',
      description: 'Two search requests; one physically cancelled; only latest row displayed.',
    });
  } finally {
    release();
    await page.goto('/');
    await page.unrouteAll({ behavior: 'wait' });
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});

test('leaving a board during page two cancels its owned read and List remains usable', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`leave-${testInfo.testId.slice(-6)}`)
  );
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let started = () => {};
  const requested = new Promise<void>((resolve) => {
    started = resolve;
  });
  try {
    const [first] = await createItemsViaAPI(request, workspace.id,
      Array.from({ length: 1005 }, (_, index) => ({ title: `Leaving card ${index}` })));
    let outgoingPages = 0;
    let cancelled = 0;
    const outgoing = (url: string) => {
      const params = new URL(url).searchParams;
      return params.has('status_id_not') && Number(params.get('page')) >= 2;
    };
    page.on('requestfailed', (req) => {
      if (outgoing(req.url())) cancelled++;
    });
    await page.route(/\/api\/v2\/items\?/, async (route) => {
      if (!outgoing(route.request().url())) return route.continue();
      outgoingPages++;
      const response = await route.fetch();
      started();
      await held;
      await route.fulfill({ response });
    });
    await page.goto(`/workspaces/${workspace.id}/board`);
    await requested;
    await page.getByTestId('workspace-nav-list').click();
    await expect(page.getByTestId(`workspace-item-row-${first.id}`)).toBeVisible();
    release();
    await expect.poll(() => cancelled).toBe(1);
    expect(outgoingPages).toBe(1);
    await page.getByTestId('list-search-input').fill('Leaving card 0');
    await expect(page.getByTestId(`workspace-item-row-${first.id}`)).toBeVisible();
    testInfo.annotations.push({
      type: 'measurement',
      description:
        '1005-item board: page two cancelled once; no further outgoing board pages; destination search usable.',
    });
  } finally {
    release();
    await page.goto('/');
    await page.unrouteAll({ behavior: 'wait' });
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});

test('workspace picker loads all pages of only its associated catalog and excludes global collections', async ({
  page,
  request,
}, testInfo) => {
  const workspaces = [];
  let globalCollection: { id: number } | undefined;
  try {
    for (const suffix of ['A', 'B'])
      workspaces.push(
        await createWorkspaceViaAPI(
          request,
          generateWorkspace(`catalog-${suffix}-${testInfo.testId.slice(-6)}`)
        )
      );
    const active = [];
    let foreign: { id: number } | undefined;
    for (let index = 0; index < 105; index++) {
      active.push(
        await createCollectionViaAPI(request, {
          name: `Active ${index}`,
          workspace_id: workspaces[0].id,
          ql_query: '',
        })
      );
      foreign = await createCollectionViaAPI(request, {
        name: `Other ${index}`,
        workspace_id: workspaces[1].id,
        ql_query: '',
      });
    }
    globalCollection = await createCollectionViaAPI(request, { name: 'Independent', ql_query: '' });
    const reads: string[] = [];
    page.on('request', (req) => {
      if (new URL(req.url()).pathname.endsWith('/api/v2/collections')) reads.push(req.url());
    });
    await page.goto(`/workspaces/${workspaces[0].id}/list`);
    await page.getByTestId('workspace-collection-select').click();
    await expect(page.getByTestId(`workspace-collection-option-${active[104].id}`)).toBeAttached();
    await expect(page.getByTestId(/^workspace-collection-option-\d+$/)).toHaveCount(105);
    await expect(page.getByTestId(`workspace-collection-option-${foreign.id}`)).toHaveCount(0);
    await expect(
      page.getByTestId(`workspace-collection-option-${globalCollection.id}`)
    ).toHaveCount(0);
    expect(reads).toHaveLength(2);
    expect(
      reads.every(
        (url) => new URL(url).searchParams.get('workspace_id') === String(workspaces[0].id)
      )
    ).toBe(true);
    await page.getByTestId(`workspace-collection-option-${active[104].id}`).click();
    await expect(page).toHaveURL(new RegExp(`/collections/${active[104].id}/list$`));
  } finally {
    await page.goto('/');
    if (globalCollection)
      expect((await request.delete(`/api/v2/collections/${globalCollection.id}`)).status()).toBe(
        204
      );
    for (const workspace of workspaces)
      expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});
