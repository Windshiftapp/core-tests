import { describe, expect, it } from 'vitest';
import { createStatusPickerConfig, priorityPickerConfig } from './pickerConfigs.js';

describe('translated catalog picker labels', () => {
  it.each([
    ['status', createStatusPickerConfig([])],
    ['priority', priorityPickerConfig],
  ])('uses the %s override for options, selection, and search', (_, config) => {
    const entity = { id: 8, name: 'Custom label', display_name: 'Eigene Bezeichnung' };

    expect(config.primary.text(entity)).toBe('Eigene Bezeichnung');
    expect(config.getLabel(entity)).toBe('Eigene Bezeichnung');
    expect(config.searchFields).toContain('display_name');
    expect(config.getValue(entity)).toBe(8);
    expect(entity.name).toBe('Custom label');
  });
});
