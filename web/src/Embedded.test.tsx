import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { Embedded, embeddedRoute } from "./Embedded";
const { reload, seen } = vi.hoisted(() => ({ reload: vi.fn(async () => {}), seen: vi.fn() }));
vi.mock("./hooks", () => ({
  useNow: () => 0,
  usePoll: () => ({ reload, data: { accounts: [
    { id: "active", present: true, disabled: false },
    { id: "disabled", present: true, disabled: true },
    { id: "removed", present: false, disabled: false },
  ] } }),
}));
vi.mock("./pages/Accounts", () => ({ AccountsPage: (props: unknown) => { seen(props); return <div>Accounts table</div>; } }));
vi.mock("./pages/Usage", () => ({ UsagePage: () => <div>Usage charts</div> }));
afterEach(() => { cleanup(); seen.mockClear(); reload.mockClear(); });
it("only accepts the two embed routes and normalizes context", () => {
  expect(embeddedRoute("#/settings")).toBeNull();
  expect(embeddedRoute("#/embed/accounts?provider=claude&theme=light")).toEqual({ page: "accounts", provider: "claude", theme: "light" });
  expect(embeddedRoute("#/embed/usage?provider=unknown")).toEqual({ page: "usage", provider: "all", theme: "dark" });
});
it("embeds the shared account page with only enabled, present accounts", () => {
  render(<Embedded route={{ page: "accounts", provider: "all", theme: "light" }} />);
  expect(screen.getByText("Accounts table")).toBeTruthy();
  expect(seen.mock.calls[0][0].overview.accounts.map((a: { id: string }) => a.id)).toEqual(["active"]);
  expect(reload).not.toHaveBeenCalled();
  expect(document.documentElement.dataset.theme).toBe("light");
});
it("manual parent refresh reloads cached data and rejects other origins", () => {
  render(<Embedded route={{ page: "usage", provider: "claude", theme: "dark" }} />);
  const data = { type: "codedaptive:quota-router:reload" };
  window.dispatchEvent(new MessageEvent("message", { source: window.parent, origin: "https://other.example", data }));
  expect(reload).not.toHaveBeenCalled();
  window.dispatchEvent(new MessageEvent("message", { source: window.parent, origin: location.origin, data }));
  expect(reload).toHaveBeenCalledOnce();
});
