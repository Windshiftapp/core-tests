import { cleanup, render, screen } from "@testing-library/svelte";
import { afterEach, expect, it, vi } from "vitest";
import ExecutionTraceModal from "./ExecutionTraceModal.svelte";

vi.mock("../../stores/i18n.svelte.js", () => ({ t: (key) => key }));
afterEach(cleanup);

it("shows script result, bounded console and API progress", () => {
	render(ExecutionTraceModal, {
		onclose: vi.fn(),
		log: {
			execution_trace: JSON.stringify([
				{
					node_id: 2,
					node_type: "execute_script",
					status: "completed",
					output: {
						result: { value: "<script>alert(1)</script>" },
						api_calls: 1,
						console: ["log: comment status 201"],
					},
				},
			]),
		},
	});
	expect(screen.getByTestId("action-script-result")).toHaveTextContent(
		"<script>alert(1)</script>",
	);
	expect(
		screen.getByTestId("action-script-result").querySelector("script"),
	).toBeNull();
	expect(screen.getByTestId("action-script-console")).toHaveTextContent(
		"comment status 201",
	);
	expect(screen.getByTestId("action-script-api-calls")).toHaveTextContent("1");
});

it("shows reconciliation and partial progress without fabricating a result", () => {
	render(ExecutionTraceModal, {
		onclose: vi.fn(),
		log: {
			status: "reconciliation_required",
			execution_trace: JSON.stringify([
				{
					node_id: 2,
					node_type: "execute_script",
					status: "failed",
					error_message: "after write",
					output: {
						api_calls: 1,
						console: ["log: write committed"],
						console_truncated: true,
					},
				},
			]),
		},
	});
	expect(screen.getByTestId("action-script-console")).toHaveTextContent(
		"write committed",
	);
	expect(
		screen.getByTestId("action-script-console-truncated"),
	).toBeInTheDocument();
	expect(
		screen.getByTestId("action-script-reconciliation"),
	).toBeInTheDocument();
	expect(screen.queryByTestId("action-script-result")).not.toBeInTheDocument();
	expect(screen.getByTestId("action-execution-trace")).toHaveTextContent(
		"after write",
	);
});
