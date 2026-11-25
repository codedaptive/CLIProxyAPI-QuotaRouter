import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { UsagePage } from "./Usage";
import type { PageProps } from "../App";
const { data } = vi.hoisted(() => {
  const counts = { requests: 10, failures: 0, input_tokens: 100, output_tokens: 20, cache_read_tokens: 50, cache_creation_tokens: 5, affinity_hits: 2, new_sessions: 1, failovers: 1, rebinds: 0 };
  const provider = { series: [], totals: counts, cache_read_share: 0.5, cache_share_basis: "test" };
  return { data: { providers: { claude: provider, codex: provider }, step: "1h0m0s", labels: { A: "Claude account", B: "Codex account" }, accounts: { A: counts, B: counts }, account_providers: { A: "claude", B: "codex" } } };
});
vi.mock("../hooks", () => ({ usePoll: () => ({ data, reload: async () => {} }) }));
vi.mock("../components/Chart", () => ({ TimeChart: () => <div>Chart</div> }));
afterEach(cleanup);
it("keeps by-account details collapsed and filters them with the provider selector", () => {
  const props = { provider: "all", reloadOverview: async () => {}, search: "", now: 0 } as PageProps;
  render(<UsagePage {...props} />);
  const details = screen.getByText("By account").closest("details");
  expect(details?.open).toBe(false);
  expect(screen.getByText("Claude account")).toBeTruthy();
  expect(screen.queryByText("Codex account")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Codex" }));
  expect(screen.getByText("Codex account")).toBeTruthy();
  expect(screen.queryByText("Claude account")).toBeNull();
});
