import { describe, expect, it } from "vitest";
import { indexRows, renderTokens, sparseIndexes } from "./rowProjection";

describe("generic row projection", () => {
	it("rejects ambiguous occurrence keys and invalid geometry", () => {
		expect(() =>
			indexRows([
				{ key: "same", estimatedSize: 40, value: null },
				{ key: "same", estimatedSize: 40, value: null },
			]),
		).toThrow("Duplicate");
		for (const estimatedSize of [0, -1, NaN, Infinity]) {
			expect(() =>
				indexRows([{ key: "row", estimatedSize, value: null }]),
			).toThrow("Invalid");
		}
	});
	it("adds distant pins sparsely and orders them by the logical sequence", () => {
		expect(
			sparseIndexes(
				[500, 501],
				["a", "missing", "b"],
				new Map([
					["a", 0],
					["b", 501],
				]),
			),
		).toEqual([0, 500, 501]);
	});
	it("emits exact gaps without changing row keys or doubling measured spacing", () => {
		const row = { key: "far", index: 4, start: 160, end: 208, size: 48 };
		expect(renderTokens([row], 400)).toEqual([
			{ kind: "gap", key: "gap:far", size: 160 },
			{ kind: "row", key: "row:far", row },
			{ kind: "gap", key: "gap:end", size: 192 },
		]);
	});
});
