import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';

vi.mock('../../api/incidents.js', () => ({
  itemIncidents: {
    get: vi.fn(),
    trigger: vi.fn(),
    acknowledge: vi.fn(),
    unacknowledge: vi.fn(),
    resolve: vi.fn(),
  },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

vi.mock('../../stores/toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  errorToast: vi.fn(),
  successToast: vi.fn(),
}));

import { itemIncidents } from '../../api/incidents.js';
import ItemIncidentPanel from './ItemIncidentPanel.svelte';

const triggeredIncident = {
  id: 7,
  status: 'triggered',
  urgency: 'high',
  policy_name: 'Primary',
  triggered_at: '2026-10-01T10:00:00Z',
  escalation_repeat_count: 0,
};

describe('ItemIncidentPanel', () => {
  it('does not request an incident for an item without an incident pointer', async () => {
    render(ItemIncidentPanel, {
      itemId: 42,
      item: { id: 42, team_id: 3 },
      canEdit: true,
      teamHasActiveEscalationPolicy: true,
    });

    expect(await screen.findByTestId('item-incident-trigger')).toBeInTheDocument();
    expect(itemIncidents.get).not.toHaveBeenCalled();
    expect(screen.queryByTestId('item-incident-loading')).not.toBeInTheDocument();
  });

  it('loads and renders the incident when the item points at one', async () => {
    itemIncidents.get.mockResolvedValue(triggeredIncident);

    render(ItemIncidentPanel, {
      itemId: 42,
      item: { id: 42, team_id: 3, incident_id: 7 },
      canEdit: true,
    });

    const panel = await screen.findByTestId('item-incident-panel');
    expect(itemIncidents.get).toHaveBeenCalledWith(42);
    expect(panel).toHaveAttribute('data-incident-status', 'triggered');
    expect(screen.getByTestId('item-incident-status')).toHaveTextContent('items.incidentTriggered');
    expect(screen.queryByTestId('item-incident-acknowledge')).not.toBeInTheDocument();
    expect(screen.queryByTestId('item-incident-resolve')).not.toBeInTheDocument();
  });

  it('lets an item editor declare an incident without granting response actions', async () => {
    itemIncidents.trigger.mockResolvedValue({ ...triggeredIncident, can_respond: false });
    render(ItemIncidentPanel, {
      itemId: 42,
      item: { id: 42, team_id: 3 },
      canEdit: true,
      teamHasActiveEscalationPolicy: true,
    });
    await fireEvent.click(await screen.findByTestId('item-incident-trigger'));
    expect(await screen.findByTestId('item-incident-panel')).toBeVisible();
    expect(screen.queryByTestId('item-incident-acknowledge')).not.toBeInTheDocument();
    expect(screen.queryByTestId('item-incident-resolve')).not.toBeInTheDocument();
    expect(screen.queryByTestId('item-incident-retrigger')).not.toBeInTheDocument();
  });

  it('removes stale responder controls after a denial and clears the panel on item change', async () => {
    itemIncidents.get.mockResolvedValue({ ...triggeredIncident, can_respond: true });
    itemIncidents.resolve.mockRejectedValueOnce(
      Object.assign(new Error('Forbidden'), { status: 403 })
    );
    const { rerender } = render(ItemIncidentPanel, {
      itemId: 42,
      item: { id: 42, team_id: 3, incident_id: 7 },
      canEdit: false,
    });
    await fireEvent.click(await screen.findByTestId('item-incident-resolve'));
    expect(screen.getByTestId('item-incident-panel')).toBeVisible();
    expect(screen.queryByTestId('item-incident-acknowledge')).not.toBeInTheDocument();
    expect(screen.queryByTestId('item-incident-resolve')).not.toBeInTheDocument();
    await rerender({ itemId: 43, item: { id: 43, team_id: 4 } });
    expect(screen.queryByTestId('item-incident-panel')).not.toBeInTheDocument();
  });

  it('hides the declare action when the team has no active escalation policy', () => {
    render(ItemIncidentPanel, {
      itemId: 42,
      item: { id: 42, team_id: 3 },
      canEdit: true,
      teamHasActiveEscalationPolicy: false,
    });

    expect(screen.queryByTestId('item-incident-trigger')).not.toBeInTheDocument();
    expect(screen.queryByTestId('item-incident-none')).not.toBeInTheDocument();
    expect(itemIncidents.get).not.toHaveBeenCalled();
  });

  it('treats a missing incident as empty when the pointer is stale', async () => {
    const notFound = Object.assign(new Error('not found'), { status: 404 });
    itemIncidents.get.mockRejectedValue(notFound);

    render(ItemIncidentPanel, {
      itemId: 42,
      item: { id: 42, team_id: 3, incident_id: 7 },
      canEdit: true,
      teamHasActiveEscalationPolicy: true,
    });

    expect(await screen.findByTestId('item-incident-trigger')).toBeInTheDocument();
    expect(itemIncidents.get).toHaveBeenCalledWith(42);
    expect(screen.queryByTestId('item-incident-panel')).not.toBeInTheDocument();
  });
});
