import { describe, expect, it } from "vitest";
import { getDashboardResizeBounds, moveDashboardWidget, resizeDashboardWidgetRow } from "./dashboardGridLayout.js";

const minimums = {
	primary: 3,
	secondary: 3,
	compact: 2,
};
const getMinWidth = (type) => minimums[type] ?? 3;

describe("dashboard widget moves", () => {
	const sections = [
		{ id: "a", widget_ids: ["first", "second"] },
		{ id: "b", widget_ids: ["third"] },
		{ id: "c", widget_ids: [] },
	];
	const widgets = [
		{ id: "second", section_id: "a", position: 20, type: "custom-widget", config: { customWidgetId: 8 }, width: 6 },
		{ id: "third", section_id: "b", position: 0 },
		{ id: "first", section_id: "a", position: 10 },
	];

	it("inserts after a card using displayed positions and preserves the configured instance", () => {
		const result = moveDashboardWidget(sections, widgets, {
			widgetId: "second", sectionId: "b", targetId: "third", after: true,
		});
		expect(result.sections.map(s => s.widget_ids)).toEqual([["first"], ["third", "second"], []]);
		expect(result.widgets.map(w => w.id)).toEqual(["first", "third", "second"]);
		expect(result.widgets[2]).toEqual({ ...widgets[0], section_id: "b", position: 1 });
		expect(widgets[0].section_id).toBe("a");
		expect(sections[0].widget_ids).toEqual(["first", "second"]);
	});

	it("moves forward within a section without skipping the anchor", () => {
		const result = moveDashboardWidget(sections, widgets, {
			widgetId: "first", sectionId: "a", targetId: "second", after: true,
		});
		expect(result.widgets.map(w => [w.id, w.position])).toEqual([["second", 0], ["first", 1], ["third", 0]]);
	});

	it("steps into adjacent sections at a boundary, including empty sections", () => {
		const result = moveDashboardWidget(sections, widgets, { widgetId: "third", step: 1 });
		expect(result.sections.map(s => s.widget_ids)).toEqual([["first", "second"], [], ["third"]]);
		const previous = moveDashboardWidget(sections, widgets, { widgetId: "third", step: -1 });
		expect(previous.sections.map(s => s.widget_ids)).toEqual([["first", "second", "third"], [], []]);
	});

	it.each([
		{ widgetId: "first", step: -1 },
		{ widgetId: "first", sectionId: "a", targetId: "first" },
		{ widgetId: "first", sectionId: "a", targetId: "second" },
		{ widgetId: "first", sectionId: "missing" },
		{ widgetId: "missing", sectionId: "a" },
		{ widgetId: "first", sectionId: "b", targetId: "second" },
	])("ignores stale and unchanged moves: %j", move => {
		expect(moveDashboardWidget(sections, widgets, move)).toBeNull();
	});
});

describe("dashboard row resizing", () => {
	it("transfers the width delta to the next widget and preserves 12 columns", () => {
		const widgets = [
			{ id: "left", type: "primary", width: 6 },
			{ id: "right", type: "secondary", width: 6 },
		];

		const result = resizeDashboardWidgetRow(widgets, "left", 8, getMinWidth);

		expect(result.width).toBe(8);
		expect(result.widgets.map(({ id, width }) => ({ id, width }))).toEqual([
			{ id: "left", width: 8 },
			{ id: "right", width: 4 },
		]);
		expect(result.widgets.reduce((sum, widget) => sum + widget.width, 0)).toBe(
			12,
		);
	});

	it("clamps expansion at the neighbour minimum", () => {
		const widgets = [
			{ id: "left", type: "primary", width: 6 },
			{ id: "right", type: "secondary", width: 6 },
		];

		const bounds = getDashboardResizeBounds(widgets, "left", getMinWidth);
		const result = resizeDashboardWidgetRow(widgets, "left", 12, getMinWidth);

		expect(bounds).toMatchObject({
			minWidth: 3,
			maxWidth: 9,
			neighbourId: "right",
		});
		expect(result.widgets.map((widget) => widget.width)).toEqual([9, 3]);
	});

	it("uses the preceding widget for the final widget in a row", () => {
		const widgets = [
			{ id: "left", type: "primary", width: 9 },
			{ id: "right", type: "secondary", width: 3 },
		];

		const result = resizeDashboardWidgetRow(widgets, "right", 6, getMinWidth);

		expect(result.widgets.map((widget) => widget.width)).toEqual([6, 6]);
	});

	it("lets a single widget resize into unused columns", () => {
		const widgets = [{ id: "single", type: "primary", width: 6 }];

		const bounds = getDashboardResizeBounds(widgets, "single", getMinWidth);
		const result = resizeDashboardWidgetRow(widgets, "single", 12, getMinWidth);

		expect(result.width).toBe(12);
		expect(result.widgets).toEqual([{ id: "single", type: "primary", width: 12 }]);
		expect(bounds).toMatchObject({
			minWidth: 3,
			maxWidth: 12,
			neighbourId: null,
		});
	});

	it("uses empty row space before shrinking a neighbour", () => {
		const widgets = [
			{ id: "left", type: "compact", width: 4 },
			{ id: "right", type: "compact", width: 4 },
		];

		const result = resizeDashboardWidgetRow(widgets, "left", 6, getMinWidth);

		expect(result.widgets.map((widget) => widget.width)).toEqual([6, 4]);
	});

	it("changes only one neighbour in a three-widget row", () => {
		const widgets = [
			{ id: "first", type: "compact", width: 4 },
			{ id: "middle", type: "compact", width: 4 },
			{ id: "last", type: "secondary", width: 4 },
		];

		const result = resizeDashboardWidgetRow(widgets, "middle", 7, getMinWidth);

		expect(result.widgets.map((widget) => widget.width)).toEqual([4, 5, 3]);
		expect(result.widgets.reduce((sum, widget) => sum + widget.width, 0)).toBe(
			12,
		);
	});
});
