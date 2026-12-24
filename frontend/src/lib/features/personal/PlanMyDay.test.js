import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { tick } from "svelte";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock('../../api/ai.js', () => ({
  ai: {
    planMyDay: vi.fn(),
  },
  llmProviders: {
    getEnabled: vi.fn(),
  },
}));

vi.mock('../../api/core.js', async (importOriginal) => ({
  ...(await importOriginal()),
  fetchAPI: vi.fn(),
}));

vi.mock("../../router.js", () => ({
  navigate: vi.fn(),
}));

vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: {
    currentUser: { id: 7, is_system_admin: false },
  },
}));

import { ai, llmProviders } from '../../api/ai.js';
import { fetchAPI } from '../../api/core.js';
import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
import PlanMyDay from "./PlanMyDay.svelte";

describe("PlanMyDay", () => {
  beforeEach(() => {
    workspacePermissions.clear();
    llmProviders.getEnabled.mockReset().mockResolvedValue(null);
    ai.planMyDay.mockReset().mockResolvedValue({
      summary: "",
      activities: [],
    });
    workspacePermissions.permissions = new Map([[20, new Set(['item.view', 'item.edit'])]]);
    fetchAPI.mockReset().mockResolvedValue({});
  });

  it("supports an empty provider list without crashing", async () => {
    render(PlanMyDay);

    await waitFor(() => {
      expect(llmProviders.getEnabled).toHaveBeenCalledOnce();
    });
    const generateButton = screen.getByTestId("plan-my-day-generate");
    expect(generateButton).toBeInTheDocument();

    await fireEvent.click(generateButton);

    await waitFor(() => {
      expect(ai.planMyDay).toHaveBeenCalledWith(null);
    });
    expect(screen.getByTestId("plan-my-day-view")).toBeInTheDocument();
  });

  it("hides Add to Calendar when no planned activity is editable", async () => {
    workspacePermissions.permissions = new Map([[20, new Set(['item.view'])]]);
    ai.planMyDay.mockResolvedValue({
      summary: "Read-only plan",
      activities: [
        { item_id: 11, item_key: 'RO-1', title: 'Read only item', workspace_id: 20, time: '09:00', duration_minutes: 30 },
      ],
    });

    render(PlanMyDay);
    await fireEvent.click(screen.getByTestId("plan-my-day-generate"));

    await screen.findByTestId('plan-my-day-activity-11');
    expect(screen.queryByTestId('plan-my-day-add-calendar')).not.toBeInTheDocument();
    expect(screen.getByTestId('plan-my-day-read-only-notice')).toBeVisible();
  });

  it("only schedules activities from workspaces where item.edit is granted", async () => {
    workspacePermissions.permissions = new Map([
      [20, new Set(['item.view', 'item.edit'])],
      [21, new Set(['item.view'])],
    ]);
    ai.planMyDay.mockResolvedValue({
      summary: "Mixed plan",
      activities: [
        { item_id: 11, item_key: 'ED-1', title: 'Editable item', workspace_id: 20, time: '09:00', duration_minutes: 30 },
        { item_id: 12, item_key: 'RO-1', title: 'Read only item', workspace_id: 21, time: '10:00', duration_minutes: 30 },
      ],
    });

    render(PlanMyDay);
    await fireEvent.click(screen.getByTestId("plan-my-day-generate"));
    const addButton = await screen.findByTestId('plan-my-day-add-calendar');
    await fireEvent.click(addButton);

    await waitFor(() => expect(fetchAPI).toHaveBeenCalledTimes(1));
    expect(fetchAPI).toHaveBeenCalledWith(
      '/items/11/schedule',
      expect.objectContaining({ method: 'POST' })
    );
    const success = await screen.findByTestId('plan-my-day-success');
    expect(success).toHaveTextContent('Scheduled 1 item; 1 skipped');

    workspacePermissions.permissions = new Map([
      [20, new Set(['item.view', 'item.edit'])],
      [21, new Set(['item.view', 'item.edit'])],
    ]);
    await tick();
    expect(success).toHaveTextContent('Scheduled 1 item; 1 skipped');
  });
});
