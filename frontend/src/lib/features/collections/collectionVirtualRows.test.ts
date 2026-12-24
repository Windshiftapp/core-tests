import { expect, it } from "vitest";
import { indexRows } from "../../virtualization/rowProjection";
import {
	collectionItemRowKey,
	collectionTreeRowKey,
} from "./collectionVirtualRows";

it("isolates matching entity IDs by workspace and linked test-case owner occurrence", () => {
	expect(collectionItemRowKey({ id: 1, workspace_id: 1 })).not.toBe(
		collectionItemRowKey({ id: 1, workspace_id: 2 }),
	);
	const first = {
		id: 5,
		isTestCase: true,
		ownerItemId: 1,
		testCaseData: { workspace_id: 2 },
	};
	const second = { ...first, ownerItemId: 2 };
	expect(collectionTreeRowKey(first)).toBe("test:1:2:5");
	expect(collectionTreeRowKey(second)).toBe("test:2:2:5");
	expect(
		collectionTreeRowKey({ id: 1, isLoadMore: true, loadMoreFor: 1 }),
	).toBe("more:1");
	expect(() =>
		indexRows(
			[first, second].map((value) => ({
				key: collectionTreeRowKey(value),
				value,
				estimatedSize: 48,
			})),
		),
	).not.toThrow();
});
