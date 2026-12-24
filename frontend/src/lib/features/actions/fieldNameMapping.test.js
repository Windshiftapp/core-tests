import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
	backendFieldName,
	conditionFieldScope,
	getFieldSelectorValue,
	scopeConditionFieldName,
	stripConditionScope,
} from '../../../../src/lib/features/actions/shared/fieldNameMapping.js';
import { BUILTIN_FIELDS, fieldsWithCapability } from '../../../../src/lib/stores/fieldConfig.js';

// The condition scope prefix is what lets an automation evaluate a field
// against the trigger item's parent (GH #267).
describe('condition field scope helpers', () => {
	it('defaults to the trigger item scope', () => {
		expect(conditionFieldScope('open_child_count')).toBe('item');
		expect(conditionFieldScope(undefined)).toBe('item');
	});

	it('detects the parent scope', () => {
		expect(conditionFieldScope('parent.open_child_count')).toBe('parent');
	});

	it('strips the parent prefix for field picker hydration', () => {
		expect(stripConditionScope('parent.open_child_count')).toBe('open_child_count');
		expect(stripConditionScope('open_child_count')).toBe('open_child_count');
		expect(stripConditionScope(undefined)).toBe('');
	});

	it('applies the parent scope while preserving the field key', () => {
		expect(scopeConditionFieldName('parent.status_id', 'parent')).toBe('parent.status_id');
		expect(scopeConditionFieldName('parent.status_id', 'item')).toBe('status_id');
		expect(scopeConditionFieldName('status_id', 'parent')).toBe('parent.status_id');
		expect(scopeConditionFieldName('', 'parent')).toBe('parent.');
	});

	it('round-trips scope switching on the same field', () => {
		const field = backendFieldName({ id: 'open_child_count' });
		expect(scopeConditionFieldName(field, 'parent')).toBe('parent.open_child_count');
		expect(
			scopeConditionFieldName(scopeConditionFieldName(field, 'parent'), 'item')
		).toBe('open_child_count');
	});
});

const OPERATIONS = ['write', 'condition', 'updateTrigger', 'itemSource'];

// Every operation the editor persists must hydrate back to the same catalog
// identity and re-emit the same backend key, so saved node configs survive a
// picker change.
describe('field wire-name contract', () => {
	it('round-trips every operation-specific wire name', () => {
		for (const field of BUILTIN_FIELDS) {
			for (const operation of OPERATIONS) {
				const wireName = field.capabilities?.[operation]?.fieldName;
				if (!wireName) continue;

				const selected = getFieldSelectorValue({ field_name: wireName }, (key) => key);
				expect(selected?.id, `${field.identifier}.${operation}`).toBe(field.identifier);
				expect(backendFieldName(selected, operation), `${field.identifier}.${operation}`).toBe(
					wireName
				);
			}
		}
	});

	it('keeps operation-specific names distinct for milestone', () => {
		const milestone = getFieldSelectorValue({ field_name: 'milestone_ids' }, (key) => key);

		expect(backendFieldName(milestone, 'write')).toBe('milestone_ids');
		expect(backendFieldName(milestone, 'condition')).toBe('milestone_ids');
		expect(backendFieldName(milestone, 'updateTrigger')).toBe('milestone_ids');
		expect(backendFieldName(milestone, 'itemSource')).toBe('milestone_id');
	});

	it('hydrates persisted legacy and pre-catalog identifiers', () => {
		expect(getFieldSelectorValue({ field_name: 'milestone_id' }, (key) => key)?.id).toBe('milestone');
		expect(getFieldSelectorValue({ field_name: 'milestones' }, (key) => key)?.id).toBe('milestone');
		expect(getFieldSelectorValue({ field_name: 'status_id' }, (key) => key)?.id).toBe('status');
		expect(getFieldSelectorValue({ field_name: 'creator_id' }, (key) => key)?.id).toBe('reporter');
		expect(getFieldSelectorValue({ field_name: 'dueDate' }, (key) => key)?.id).toBe('due_date');
		expect(getFieldSelectorValue({ field_name: 'createdAt' }, (key) => key)?.id).toBe('created_at');
		expect(getFieldSelectorValue({ field_name: 'estimate_minutes' }, (key) => key)?.id).toBe('estimate');
	});

	it('still hydrates custom-field configs by id', () => {
		const selected = getFieldSelectorValue({
			target: 'custom_field',
			custom_field_id: 44,
			field_display_name: 'Approver groups',
			field_type: 'multiselect',
		});

		expect(selected).toMatchObject({
			id: 'cf_44',
			customFieldId: 44,
			name: 'Approver groups',
			type: 'multiselect',
			isCustom: true,
		});
		expect(backendFieldName(selected, 'write')).toBe('custom_field_44');
	});

	it('offers only targets the set_field parser accepts', () => {
		const actionSource = readFileSync(
			resolve(process.cwd(), '../internal/services/action_service.go'),
			'utf8'
		);
		const catalogSource = readFileSync(
			resolve(process.cwd(), '../internal/services/actioncatalog/validate.go'),
			'utf8'
		);
		const parserBody = functionBody(actionSource, 'parseActionSetFieldValue') +
			functionBody(catalogSource, 'IsNullableReference');
		const accepted = new Set(
			[...parserBody.matchAll(/case\s+([^:]+):/g)].flatMap((match) =>
				[...match[1].matchAll(/"([^"]+)"/g)].map((literal) => literal[1])
			)
		);

		// These are routed to dedicated executors before reaching the parser.
		const routed = new Set(['status_id', 'milestone_ids', 'milestone_id']);
		for (const field of fieldsWithCapability('write')) {
			const target = field.capabilities.write.fieldName;
			if (routed.has(target)) continue;
			expect(
				accepted.has(target),
				`${target} is offered by the Set Field picker but parseActionSetFieldValue rejects it`
			).toBe(true);
		}
	});
});

function functionBody(source, name) {
	const start = source.indexOf(`func ${name}(`);
	if (start < 0) throw new Error(`function ${name} not found`);
	const rest = source.slice(start);
	const end = rest.indexOf('\nfunc ');
	return end < 0 ? rest : rest.slice(0, end);
}
