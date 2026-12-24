import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import Button from './Button.svelte';
import CompositeFieldHarness from './CompositeFieldHarness.svelte';
import FieldContractHarness from './FieldContractHarness.svelte';
import SelectField from './SelectField.svelte';
import StatusButton from './StatusButton.svelte';
import TabStrip from './TabStrip.svelte';
import Tabs from './Tabs.svelte';
import TextareaField from './TextareaField.svelte';
import TextField from './TextField.svelte';

describe('field accessibility contracts', () => {
  it.each([
    ['text', TextField, 'textbox'],
    ['textarea', TextareaField, 'textbox'],
    ['select', SelectField, 'combobox'],
  ])('gives each %s field a stable unique label association', async (_name, Component, role) => {
    const first = render(Component, { label: 'First field', dataTestid: 'first' });
    const second = render(Component, { label: 'Second field' });
    const firstControl = screen.getByRole(role, { name: 'First field' });
    const secondControl = screen.getByRole(role, { name: 'Second field' });
    expect(firstControl.id).toBeTruthy();
    expect(secondControl.id).not.toBe(firstControl.id);
    const id = firstControl.id;
    await first.rerender({ label: 'Renamed field' });
    expect(screen.getByRole(role, { name: 'Renamed field' }).id).toBe(id);
    second.unmount();
    render(Component, { label: 'Third field', id: 'explicit-field' });
    expect(screen.getByRole(role, { name: 'Third field' })).toHaveAttribute('id', 'explicit-field');
  });

  it('associates rich raw labels with non-native picker triggers and isolates composite child IDs', async () => {
    const view = render(CompositeFieldHarness);
    const owner = screen.getByTestId('owner');
    expect(owner).toHaveAccessibleName('Owner');
    expect(owner).toHaveAccessibleDescription('Choose an owner');
    expect(owner).toHaveAttribute('aria-required', 'true');
    await fireEvent.click(screen.getByTestId('owner-label'));
    expect(owner).toHaveFocus();
    expect(screen.getByTestId('due')).toHaveAccessibleName('Due');
    expect(screen.getByTestId('due-time')).toHaveAccessibleName('common.time');
    const ids = [...document.querySelectorAll('[id]')].map((node) => node.id);
    expect(new Set(ids).size).toBe(ids.length);
    await view.rerender({ error: 'Owner is required' });
    expect(owner).toHaveAttribute('aria-invalid', 'true');
    expect(owner).toHaveAccessibleDescription('Owner is required');
  });

  it.each([false, true])(
    'connects helper/error state to the actual control (picker=%s)',
    async (picker) => {
      const view = render(FieldContractHarness, { picker });
      const control = screen.getByTestId('field-control');
      expect(control).toHaveAccessibleName('Region');
      expect(control).toHaveAccessibleDescription('Existing description Choose your region');
      expect(
        control.getAttribute('required') !== null ||
          control.getAttribute('aria-required') === 'true'
      ).toBe(true);
      await view.rerender({ error: 'Region is required' });
      expect(control).toHaveAttribute('aria-invalid', 'true');
      expect(control).toHaveAccessibleDescription('Existing description Region is required');
      expect(screen.getByRole('alert')).toHaveTextContent('Region is required');
      await view.rerender({ error: '' });
      expect(control).not.toHaveAttribute('aria-invalid');
      expect(control).toHaveAccessibleDescription('Existing description Choose your region');
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    }
  );
});

describe('action accessibility contracts', () => {
  it('keeps an icon action named before its tooltip mounts and describes the button on focus', async () => {
    render(Button, { title: 'Delete report', dataTestid: 'delete' });
    const button = screen.getByTestId('delete');
    expect(button).toHaveAccessibleName('Delete report');
    button.focus();
    await fireEvent.focus(button);
    await waitFor(() => expect(screen.getByRole('tooltip')).toHaveTextContent('Delete report'));
    expect(button).toHaveAccessibleDescription('Delete report');
    await fireEvent.keyDown(button, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('tooltip')).not.toBeInTheDocument());
    expect(button).toHaveAccessibleName('Delete report');
  });

  it('exposes exact result toggle state without changing activation', async () => {
    const onclick = vi.fn();
    const view = render(StatusButton, {
      status: 'passed',
      selected: false,
      onclick,
      dataTestid: 'result',
    });
    const button = screen.getByTestId('result');
    expect(button).toHaveAttribute('aria-pressed', 'false');
    await fireEvent.click(button);
    expect(onclick).toHaveBeenCalledTimes(1);
    await view.rerender({ selected: true });
    expect(button).toHaveAttribute('aria-pressed', 'true');
    await view.rerender({ disabled: true });
    expect(button).toBeDisabled();
  });
});

describe('local tab contracts', () => {
  it('connects a Tabs panel to the selected local tab', async () => {
    render(Tabs, {
      tabs: [
        { id: 'a', label: 'Alpha' },
        { id: 'b', label: 'Beta' },
      ],
    });
    const alpha = screen.getByRole('tab', { name: 'Alpha' });
    const beta = screen.getByRole('tab', { name: 'Beta' });
    const panel = screen.getByRole('tabpanel');
    expect(alpha).toHaveAttribute('aria-controls', panel.id);
    expect(panel).toHaveAttribute('aria-labelledby', alpha.id);
    await fireEvent.keyDown(alpha, { key: 'End' });
    expect(panel).toHaveAttribute('aria-labelledby', beta.id);
    expect(beta).toHaveFocus();
  });
  it('uses one tab stop and automatic arrow/Home/End activation', async () => {
    const onTabChange = vi.fn();
    render(TabStrip, {
      tabs: [
        { id: 'a', label: 'Alpha' },
        { id: 'b', label: 'Beta' },
        { id: 'c', label: 'Gamma' },
      ],
      activeTab: 'a',
      onTabChange,
    });
    const tabs = screen.getAllByRole('tab');
    expect(tabs.map((tab) => tab.tabIndex)).toEqual([0, -1, -1]);
    tabs[0].focus();
    await fireEvent.keyDown(tabs[0], { key: 'ArrowRight' });
    expect(tabs[1]).toHaveFocus();
    expect(tabs[1]).toHaveAttribute('aria-selected', 'true');
    expect(onTabChange).toHaveBeenLastCalledWith('b');
    await fireEvent.keyDown(tabs[1], { key: 'End' });
    expect(tabs[2]).toHaveFocus();
    await fireEvent.keyDown(tabs[2], { key: 'ArrowRight' });
    expect(tabs[0]).toHaveFocus();
    await fireEvent.keyDown(tabs[0], { key: 'Home' });
    expect(tabs[0]).toHaveFocus();
  });
});
