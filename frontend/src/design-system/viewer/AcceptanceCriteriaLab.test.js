import { fireEvent, render, screen } from "@testing-library/svelte";
import { beforeEach, describe, expect, it } from "vitest";
import AcceptanceCriteriaLab from "./pages/AcceptanceCriteriaLab.svelte";

beforeEach(() => {
	document.body.innerHTML = "";
});

describe("acceptance criteria lab", () => {
	it("toggles native checkboxes from the full item and updates completion", async () => {
		render(AcceptanceCriteriaLab);

		const criterion = screen.getByTestId("acceptance-criterion-confirmation");
		const input = screen.getByTestId("acceptance-criterion-confirmation-input");

		expect(input).not.toBeChecked();
		expect(screen.getByText("2 of 4 met")).toBeInTheDocument();

		await fireEvent.click(criterion);

		expect(input).toBeChecked();
		expect(screen.getByText("3 of 4 met")).toBeInTheDocument();

		await fireEvent.click(input);

		expect(input).not.toBeChecked();
		expect(screen.getByText("2 of 4 met")).toBeInTheDocument();
	});

	it("names the keyboard instructions and keeps every native checkbox focusable", () => {
		render(AcceptanceCriteriaLab);

		const group = screen.getByRole("group", {
			name: "Acceptance criteria",
		});
		expect(group).toHaveAccessibleDescription(
			"Tab moves between criteria. Press Space to check or uncheck the focused criterion.",
		);

		const inputs = screen.getAllByRole("checkbox");
		expect(inputs).toHaveLength(4);
		for (const input of inputs) {
			expect(input).toHaveAttribute("type", "checkbox");
			expect(input).not.toHaveAttribute("tabindex", "-1");
		}

		inputs[1].focus();
		expect(inputs[1]).toHaveFocus();
		expect(group).toContainElement(inputs[1]);
		expect(screen.getByText("2 of 4 met")).toHaveAttribute(
			"aria-atomic",
			"true",
		);
	});

	it("places the criteria in an item detail screen with working activity tabs", async () => {
		render(AcceptanceCriteriaLab);

		expect(
			screen.getByText("Publish the mobile app release"),
		).toBeInTheDocument();
		expect(screen.getByText("Release team")).toBeInTheDocument();
		expect(
			screen.getByTestId("acceptance-lab-activity-panel"),
		).toHaveTextContent("The release candidate is ready");

		await fireEvent.click(screen.getByTestId("acceptance-lab-tab-history"));

		expect(screen.getByTestId("acceptance-lab-tab-history")).toHaveAttribute(
			"aria-selected",
			"true",
		);
		expect(
			screen.getByTestId("acceptance-lab-activity-panel"),
		).toHaveTextContent("moved this item from In progress to In review");
	});
});
