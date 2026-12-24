import { createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';
import { generateWorkspace } from '../fixtures/test-data';

test('issue sync keeps the saved repository until the configuration is removed', async ({
  page,
  request,
  allowConsoleError,
}) => {
  const stamp = Date.now();
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace(`issue-sync-${stamp}`));
  const connections = `/api/workspaces/${workspace.id}/scm-connections`;
  const create = async (path: string, data: Record<string, unknown>) => {
    const response = await request.post(path, { headers, data });
    expect(response.status(), await response.text()).toBe(201);
    return (await response.json()).id as number;
  };
  let provider: number | undefined;
  try {
    provider = await create('/api/admin/scm-providers', {
      slug: `issue-sync-${stamp}`,
      name: `Issue sync ${stamp}`,
      provider_type: 'github',
      auth_method: 'pat',
      enabled: true,
    });
    const connection = await create(connections, { scm_provider_id: provider });
    const link = (name: string) =>
      create(`${connections}/${connection}/repositories`, {
        repository_external_id: `${stamp}-${name}`,
        repository_name: `org/${name}`,
        repository_url: `https://example.org/org/${name}`,
      });
    const first = await link('first');
    const second = await link('second');
    await page.goto(`/workspaces/${workspace.id}/settings/issue-sync`);
    const repository = page.getByTestId('issue-sync-repository');
    const save = page.getByTestId('issue-sync-save');
    const comments = page.getByTestId('issue-sync-comments');
    await repository.selectOption(String(second));
    allowConsoleError(/\/issue-sync\/preflight/);
    const enabled = page.getByTestId('issue-sync-enabled');
    await enabled.click();
    await expect(page.getByTestId('issue-sync-access')).toContainText('configure a workspace token');
    await expect(save).toBeDisabled();
    await expect(repository).toBeEnabled();
    await enabled.click();
    await save.click();
    await expect(page.getByTestId('issue-sync-delete')).toBeVisible();
    await expect(repository).toBeDisabled();
    await page.reload();
    await expect(repository).toHaveValue(String(second));
    await expect(repository).toBeDisabled();

    await comments.click();
    const updated = page.waitForResponse(
      (response) =>
        response.request().method() === 'PUT' &&
        response.url().endsWith(`/api/workspaces/${workspace.id}/issue-sync`)
    );
    await save.click();
    expect((await updated).status()).toBe(200);
    await page.reload();
    await expect(comments).toHaveAttribute('aria-checked', 'true');
    await expect(repository).toHaveValue(String(second));
    await expect(repository).toBeDisabled();

    await page.getByTestId('issue-sync-delete').click();
    await page.getByTestId('dialog-confirm').click();
    await expect(repository).toBeEnabled();
    await expect(repository).toHaveValue('0');
    await repository.selectOption(String(first));
    await save.click();
    await expect(page.getByTestId('issue-sync-delete')).toBeVisible();
    await expect(repository).toBeDisabled();
    await page.reload();
    await expect(repository).toHaveValue(String(first));
    await expect(repository).toBeDisabled();
    await expect(comments).toHaveAttribute('aria-checked', 'false');
  } finally {
    if (provider) {
      expect(
        (await request.delete(`/api/admin/scm-providers/${provider}`, { headers })).status()
      ).toBe(204);
    }
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })).status()).toBe(
      204
    );
  }
});
