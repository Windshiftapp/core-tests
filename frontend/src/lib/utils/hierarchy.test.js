import { describe, expect, test } from "vitest";

import { canHaveChildren, canItemTypeBeChildOf, childItemTypesForLevel, childItemTypesForParent, GENERIC_SUBTASK_HIERARCHY_LEVEL, isGenericSubtaskType, sortItemTypesByHierarchy } from "./hierarchy.js";

const epic = { id: 1, name: "Epic", hierarchy_level: 0, sort_order: 1 };
const story = { id: 2, name: "Story", hierarchy_level: 1, sort_order: 2 };
const task = { id: 3, name: "Task", hierarchy_level: 2, sort_order: 3 };
const genericSubtask = {
	id: 4,
	name: "Sub-task",
	hierarchy_level: GENERIC_SUBTASK_HIERARCHY_LEVEL,
	sort_order: 4,
};

describe("generic subtask hierarchy", () => {
	test("recognizes level -1 as the generic subtask sentinel", () => {
		expect(isGenericSubtaskType(genericSubtask)).toBe(true);
		expect(isGenericSubtaskType(task)).toBe(false);
	});

	test.each([
		epic,
		story,
		task,
	])("allows a generic subtask below regular parent $name", (parentType) => {
		expect(canItemTypeBeChildOf(genericSubtask, parentType)).toBe(true);
	});

	test("treats a generic subtask as terminal", () => {
		expect(canItemTypeBeChildOf(task, genericSubtask)).toBe(false);
		expect(canItemTypeBeChildOf(genericSubtask, genericSubtask)).toBe(false);
		expect(
			childItemTypesForParent(
				[epic, story, task, genericSubtask],
				genericSubtask,
			),
		).toEqual([]);
	});

	test("keeps the adjacent-level rule for regular item types", () => {
		expect(canItemTypeBeChildOf(story, epic)).toBe(true);
		expect(canItemTypeBeChildOf(task, epic)).toBe(false);
		expect(
			childItemTypesForParent([epic, story, task, genericSubtask], epic),
		).toEqual([story, genericSubtask]);
	});

	test("sorts the generic subtask after regular hierarchy levels", () => {
		expect(
			sortItemTypesByHierarchy([genericSubtask, task, epic, story]),
		).toEqual([epic, story, task, genericSubtask]);
	});
});

describe("childItemTypesForLevel", () => {
	test("returns the next level plus generic subtasks for a known level", () => {
		expect(
			childItemTypesForLevel([epic, story, task, genericSubtask], 0),
		).toEqual([story, genericSubtask]);
	});

	test("treats a numeric string level like a number", () => {
		expect(childItemTypesForLevel([epic, story, task], "1")).toEqual([task]);
	});

	test("returns nothing when the parent level is unknown", () => {
		expect(childItemTypesForLevel([epic, story], null)).toEqual([]);
		expect(childItemTypesForLevel([epic, story], undefined)).toEqual([]);
		expect(childItemTypesForLevel([epic, story], "nope")).toEqual([]);
	});

	test("treats the generic subtask level as terminal", () => {
		expect(
			childItemTypesForLevel(
				[epic, story, task, genericSubtask],
				GENERIC_SUBTASK_HIERARCHY_LEVEL,
			),
		).toEqual([]);
	});
});

describe("canHaveChildren", () => {
	test("is true only when a child type is available", () => {
		const types = [epic, story, task, genericSubtask];
		expect(canHaveChildren(types, epic)).toBe(true);
		// A generic subtask is a valid child of any regular parent.
		expect(canHaveChildren(types, task)).toBe(true);
		// Without a next level or a generic subtask, the deepest type is terminal.
		expect(canHaveChildren([epic, story, task], task)).toBe(false);
		expect(canHaveChildren(types, genericSubtask)).toBe(false);
		expect(canHaveChildren(types, undefined)).toBe(false);
	});
});
