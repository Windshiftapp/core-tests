import { expect, type Page } from '../fixtures/context-path';

/**
 * Page Object for Workspace Management
 */
export class WorkspacePage {
  readonly page: Page;

  constructor(page: Page) {
    this.page = page;
  }

  // Selectors
  readonly workspacesLink = 'a:has-text("Workspaces")';
  readonly createButton = '[data-testid="workspaces-create"]';
  readonly workspaceModal = 'div[role="dialog"]';
  readonly nameInput = '#workspace-name';
  readonly keyInput = '#workspace-key';
  readonly workspaceRow = 'tbody tr';
  readonly successToast =
    'text=created successfully, text=updated successfully, text=deleted successfully';
  readonly errorToast = '.error, .error-message, [role="alert"]';

  /**
   * Wait for the cached workspace-directory page the admin table renders.
   * The directory is a single bounded read (`page_size` of 50 for the table and
   * 200 for the shared cache), so it never walks a multi-page chain — waiting
   * for a "last page" response only matched while the tenant had fewer
   * workspaces than one page.
   */
  private directorySettled() {
    return this.page.waitForResponse(async (response) => {
      if (response.request().method() !== 'GET' || !response.url().includes('/api/v2/workspaces?')) {
        return false;
      }
      if (!response.ok()) return false;
      const body = await response.json().catch(() => null);
      return Array.isArray(body?.data) && body?.pagination != null;
    });
  }

  /**
   * Navigate to workspaces page
   */
  async goto() {
    // The directory read resolves after 'load' under full-suite load, and
    // callers assert on rows right after, so wait for that response.
    let settled = this.directorySettled();
    await this.page.goto('/workspaces');
    if (!(await settled.then(() => true).catch(() => false))) {
      // A failed directory request leaves the shared cache retryable but empty
      // for the session; reload once for a clean second pass.
      settled = this.directorySettled();
      await this.page.reload();
      await settled;
    }
  }

  /**
   * Navigate via menu
   */
  async navigateViaMenu() {
    await this.page.click(this.workspacesLink);
  }

  /**
   * Click create workspace button and wait for the form to mount.
   * The CreateModal is lazily loaded — the dialog backdrop appears before the form.
   */
  async clickCreate() {
    await this.page.click(this.createButton);
    await expect(this.page.locator(this.nameInput)).toBeVisible();
  }

  /**
   * Fill the quick-create form. Descriptions are edited in workspace settings.
   */
  async fillForm(data: { name: string; key?: string; description?: string }) {
    // Name field — clear and type char-by-char to trigger Svelte reactivity
    const nameField = this.page.locator(this.nameInput);
    await nameField.click();
    await nameField.fill(''); // clear any existing value
    await nameField.pressSequentially(data.name, { delay: 30 });

    // Key field — only fill if explicitly provided (name auto-generates key)
    if (data.key) {
      const keyField = this.page.locator(this.keyInput);
      await keyField.click();
      await keyField.fill(''); // clear auto-generated value
      await keyField.pressSequentially(data.key, { delay: 30 });
    }
  }

  /**
   * Submit the create modal form by clicking the submit button.
   */
  async clickSave() {
    const submitBtn = this.page.locator('#create-modal-submit');
    await submitBtn.waitFor({ state: 'visible', timeout: 5000 });
    await submitBtn.click();
    // `createWorkspace` follows up with a strict "modal detached" wait, so
    // nothing more is needed here.
  }

  /**
   * Create a new workspace
   */
  async createWorkspace(data: { name: string; key?: string; description?: string }) {
    await this.goto();
    await this.clickCreate();
    await this.fillForm(data);
    const createResponse = this.page.waitForResponse(
      (response) =>
        response.request().method() === 'POST' &&
        response.url().includes('/api/v2/workspaces') &&
        response.status() === 201,
    );
    await this.clickSave();
    const created = (await (await createResponse).json()).data;

    // After creation, the app closes the modal and navigates to /workspaces/{id}.
    // Wait for modal to disappear (detached or hidden) — works reliably for SPA navigation.
    await this.page.locator(this.workspaceModal).waitFor({ state: 'detached', timeout: 15000 });

    if (data.description) {
      await this.page.goto(`/workspaces/${created.id}/settings/general`);
      await expect(this.page.locator(this.nameInput)).toHaveValue(data.name);
      await this.page.locator('#workspace-description').fill(data.description);
      const saved = this.page.waitForResponse((response) =>
        response.request().method() === 'PATCH' &&
        new URL(response.url()).pathname.endsWith(`/api/v2/workspaces/${created.id}`)
      );
      await this.page.getByTestId('workspace-settings-save').click();
      expect((await saved).ok()).toBeTruthy();
      await this.page.reload();
      await expect(this.page.locator('#workspace-description')).toHaveValue(data.description);
    }

    // The directory pages at 50 rows, so locate the new workspace through the
    // server-side search instead of assuming it lands on page one.
    await this.goto();
    await this.searchDirectory(data.name);
    await expect(this.page.getByTestId(`workspace-row-${created.id}`)).toBeVisible();
    return created;
  }

  /**
   * The admin directory is one server page, so column sorting only reorders the
   * rows already fetched. Resolve a workspace through the server-side search,
   * which keeps it reachable no matter how large the directory grows.
   */
  private async searchDirectory(name: string) {
    const search = this.page
      .getByTestId('main-content-scroll')
      .getByTestId('workspaces-search');
    const filtered = this.page.waitForResponse((response) => {
      if (response.request().method() !== 'GET') return false;
      const url = new URL(response.url());
      return url.pathname.endsWith('/api/v2/workspaces') && url.searchParams.get('search') === name;
    });
    await search.fill(name);
    await filtered;
  }

  /**
   * Find workspace by name
   */
  async findWorkspaceByName(name: string) {
    await this.searchDirectory(name);
    return this.page.locator(`${this.workspaceRow}:has-text("${name}")`).first();
  }

  /**
   * Verify workspace exists
   */
  async verifyWorkspaceExists(name: string) {
    const workspace = await this.findWorkspaceByName(name);
    await expect(workspace).toBeVisible({ timeout: 10000 });
  }

  /**
   * Click on a workspace to view details
   */
  async clickWorkspace(name: string) {
    const workspace = await this.findWorkspaceByName(name);
    await workspace.click();
    // The row navigates to /workspaces/{id}, which then redirects to the
    // workspace's default view. Under load that redirect can lag, so bound
    // the wait explicitly instead of the 5s expect default.
    await expect(this.page).toHaveURL(/\/workspaces\/\d+\/board(?:[/?]|$)/, { timeout: 15000 });
    await expect(this.page.getByTestId('board-view')).toBeVisible();
  }

  /**
   * Get the numeric workspace ID by navigating to the workspace list,
   * clicking the workspace row, and extracting the ID from the resulting URL.
   */
  async getWorkspaceId(name: string): Promise<string> {
    await this.goto();
    await this.clickWorkspace(name);
    const match = this.page.url().match(/\/workspaces\/(\d+)/);
    if (!match) throw new Error(`Cannot extract workspace ID from URL: ${this.page.url()}`);
    return match[1];
  }

  /**
   * Open dropdown menu for a workspace row
   */
  private async openRowDropdown(name: string) {
    const row = await this.findWorkspaceByName(name);
    await row.locator('button').last().click();
    await this.page.locator('button[role="menuitem"]').first().waitFor({ state: 'visible', timeout: 5000 });
  }

  /**
   * Click a menuitem from the open dropdown
   */
  private async clickMenuItem(text: string) {
    await this.page.locator('button[role="menuitem"]').filter({ hasText: text }).click();
  }

  /**
   * Extract workspace ID from the current URL after navigating to a workspace.
   * URL pattern: /workspaces/{id} or /workspaces/{id}/settings/...
   */
  private getWorkspaceIdFromUrl(): string {
    const match = this.page.url().match(/\/workspaces\/(\d+)/);
    if (!match) throw new Error(`Cannot extract workspace ID from URL: ${this.page.url()}`);
    return match[1];
  }

  /**
   * Edit a workspace.
   * The "Edit" dropdown item navigates to /workspaces/{id}. From there we go
   * to the settings/general tab and update fields.
   */
  async editWorkspace(
    currentName: string,
    newData: {
      name?: string;
      description?: string;
    }
  ) {
    await this.goto();

    // Open dropdown and click Edit — this navigates to /workspaces/{id}
    await this.openRowDropdown(currentName);
    await this.clickMenuItem('Edit');
    await this.page.waitForURL(/\/workspaces\/\d+/, { timeout: 10000 });

    // Extract workspace ID from URL then navigate to settings/general
    const workspaceId = this.getWorkspaceIdFromUrl();
    await this.page.goto(`/workspaces/${workspaceId}/settings/general`);

    // Wait for the workspace to finish loading (name input populated) before
    // editing — an in-flight load can otherwise clobber freshly typed values.
    const nameField = this.page.locator(this.nameInput);
    await expect(nameField).not.toHaveValue('', { timeout: 10000 });

    // The v2 PATCH contract has no workspace key; the form must not offer it.
    await expect(this.page.locator(this.keyInput)).toBeDisabled();

    // Settings page uses standard Input/Textarea components with proper IDs
    if (newData.name) {
      await nameField.fill(newData.name);
    }
    if (newData.description) {
      // Settings page uses a plain Textarea, not MilkdownEditor
      await this.page.fill('#workspace-description', newData.description);
    }

    // Click "Save Changes" and wait for the PATCH to complete
    const saveRequest = this.page.waitForResponse(
      (res) => res.request().method() === 'PATCH' && res.url().includes('/workspaces/'),
      { timeout: 10000 }
    );
    await this.page.click('button:has-text("Save Changes")');
    const response = await saveRequest;
    expect(response.ok(), `workspace PATCH failed: ${response.status()}`).toBeTruthy();

    // If name was updated, navigate to list and verify
    if (newData.name) {
      await this.goto();
      await this.verifyWorkspaceExists(newData.name);
    }
  }

  /**
   * Delete a workspace.
   * Navigate to workspace settings → Remove Workspace tab → confirm deletion.
   */
  async deleteWorkspace(name: string) {
    await this.goto();

    // Open the workspace dropdown and click Edit — navigates to /workspaces/{id}
    await this.openRowDropdown(name);
    await this.clickMenuItem('Edit');
    await this.page.waitForURL(/\/workspaces\/\d+/, { timeout: 10000 });

    // Navigate to danger tab (labeled "Remove Workspace")
    const workspaceId = this.getWorkspaceIdFromUrl();
    await this.page.goto(`/workspaces/${workspaceId}/settings/danger`);

    // Reveal the confirmation form via the stable testid (the button's
    // styling uses design-system tokens, not a fixed class).
    await this.page.getByTestId('delete-workspace-open').click();

    // Wait for confirmation input to appear
    await this.page.locator('#delete-confirm').waitFor({ state: 'visible', timeout: 5000 });

    // Type the workspace name in the confirmation input
    await this.page.fill('#delete-confirm', name);

    // Click confirm (disabled until the exact workspace name is typed)
    await this.page.getByTestId('delete-workspace-confirm').click();

    // After deletion, the app redirects to /workspaces after a 1s delay
    await this.page.waitForURL(/\/workspaces$/, { timeout: 15000 });
  }

  /**
   * Verify workspace does not exist
   */
  async verifyWorkspaceDoesNotExist(name: string, workspaceId?: string) {
    // Re-enter through goto() so the paged fetch chain has settled before
    // absence is asserted — an in-flight list renders an empty table.
    await this.goto();
    const row = workspaceId
      ? this.page.getByTestId(`workspace-row-${workspaceId}`)
      : this.page.locator(`${this.workspaceRow}:has-text("${name}")`).first();
    // The table mounts 50 rows per page, so absence must hold on every page,
    // not just the first one. Walk pages until the pager reports the end.
    const nextButton = this.page.getByTestId('table-pagination-next');
    const status = this.page.getByTestId('table-pagination-status');
    // 40 pages × 50 rows bounds the walk; a larger directory is a test bug.
    for (let pageNumber = 0; pageNumber < 40; pageNumber++) {
      await expect(row).not.toBeVisible();
      if (!(await nextButton.isVisible())) return;
      if (await nextButton.isDisabled()) return;
      const pageLabel = await status.textContent();
      await nextButton.click();
      await expect(status).not.toHaveText(pageLabel ?? '');
    }
    throw new Error('workspace table exceeded 40 pages; widen the bound or shrink fixtures');
  }

  /**
   * Get workspace count
   */
  async getWorkspaceCount(): Promise<number> {
    // A previous lookup leaves the server-side search applied; count the first
    // page of the unfiltered directory instead.
    await this.goto();
    return this.page.locator(this.workspaceRow).count();
  }

  /**
   * Search for workspace
   */
  async searchWorkspace(query: string) {
    const searchInput = this.page.locator('input[type="search"], input[placeholder*="Search"]');
    await searchInput.fill(query);
    // Debounced filter refreshes the list; wait for the network to settle.
    await this.page.waitForLoadState('networkidle', { timeout: 5000 }).catch(() => {});
  }
}
