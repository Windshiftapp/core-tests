import { expect, test } from '../fixtures/context-path';

test('operator policy disables privileged settings on direct navigation', async ({ page }) => {
  expect(process.env.WINDSHIFT_OPERATOR_POLICY, 'Start the server with the operator-policy fixture').toBeTruthy();
  await page.goto('/admin/security');
  await expect(page.getByTestId('security-plugin-execution-toggle')).toBeDisabled();
  await page.goto('/admin/llm-connections');
  await expect(page.getByTestId('operator-controls-ai-restricted')).toBeVisible();
});
