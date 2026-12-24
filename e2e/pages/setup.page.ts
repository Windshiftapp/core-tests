import { expect, type Page, type Response } from "../fixtures/context-path";

/** Browser interactions for the five-step first-install assistant. */
export class SetupPage {
	private readonly page: Page;
	readonly setupModal;
	readonly adminHeading;
	readonly modulesHeading;
	readonly sourceControlHeading;
	readonly workspaceHeading;
	readonly validationError;
	readonly testManagementToggle;

	constructor(page: Page) {
		this.page = page;
		this.setupModal = page.getByTestId("setup-modal");
		this.adminHeading = page.getByTestId("setup-admin-heading");
		this.modulesHeading = page.getByTestId("setup-modules-heading");
		this.sourceControlHeading = page.getByTestId("setup-source-control-heading");
		this.workspaceHeading = page.getByTestId("setup-workspace-heading");
		this.validationError = page.getByTestId("setup-validation-error");
		this.testManagementToggle = page.getByTestId("setup-test-management");
	}

	async goto() {
		await this.page.goto("/");
		await this.setupModal.waitFor({ state: "visible", timeout: 10000 });
		await this.page.getByTestId("setup-next").click();
		await this.adminHeading.waitFor({ state: "visible", timeout: 10000 });
	}

	async verifySetupVisible() {
		await expect(this.setupModal).toBeVisible();
		await expect(this.adminHeading).toBeVisible();
	}

	async fillAdminUserForm(data: {
		email: string;
		username: string;
		password: string;
		firstName: string;
		lastName: string;
	}) {
		const email = this.page.locator("#email");
		await email.click();
		await email.pressSequentially(data.email);
		await expect(email).toHaveValue(data.email);
		await this.page.locator("#username").fill(data.username);
		await this.page.locator("#password").fill(data.password);
		await this.page.locator("#confirm_password").fill(data.password);
		await this.page.locator("#first_name").fill(data.firstName);
		await this.page.locator("#last_name").fill(data.lastName);
	}

	async continueToModules() {
		await this.page.getByTestId("setup-next").click();
	}

	async setTestManagement(enabled: boolean) {
		const checked =
			(await this.testManagementToggle.getAttribute("aria-checked")) === "true";
		if (checked !== enabled) await this.testManagementToggle.click();
	}

	/**
	 * Completes the initial setup call, then skips the post-auth source-control
	 * and workspace steps. Those steps are covered separately; this keeps the
	 * first-install contract focused on admin creation and session handoff.
	 */
	async completeSetup(): Promise<Response> {
		const responsePromise = this.page.waitForResponse((response) =>
			response.url().includes("/api/setup/complete"),
		);
		await this.page.getByTestId("setup-next").click();
		const response = await responsePromise;
		await this.sourceControlHeading.waitFor({ state: "visible", timeout: 10000 });
		await this.page.getByTestId("setup-skip-source-control").click();
		await this.workspaceHeading.waitFor({ state: "visible", timeout: 10000 });
		await this.page.getByTestId("setup-skip-workspace").click();
		await this.page.waitForLoadState("domcontentloaded");
		return response;
	}

	async verifySetupCompleted() {
		await expect(this.setupModal).not.toBeVisible({ timeout: 15000 });
	}
}
