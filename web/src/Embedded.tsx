import { useEffect, useState } from "react";
import { AccountsPage } from "./pages/Accounts";
import { UsagePage } from "./pages/Usage";
import { useNow, usePoll } from "./hooks";
import type { Overview } from "./types";

export function embeddedRoute(hash: string) {
  const [path, query] = hash.split("?");
  if (path !== "#/embed/accounts" && path !== "#/embed/usage") return null;
  const params = new URLSearchParams(query);
  const provider = params.get("provider") === "codex" ? "codex" : params.get("provider") === "claude" ? "claude" : "all";
  return { page: path.endsWith("accounts") ? "accounts" : "usage", provider, theme: params.get("theme") === "light" ? "light" : "dark" } as const;
}

export function Embedded({ route }: { route: NonNullable<ReturnType<typeof embeddedRoute>> }) {
  const overview = usePoll<Overview>("/overview", 30000);
  const now = useNow();
  const [search, setSearch] = useState("");
  useEffect(() => {
    const receive = (event: MessageEvent) => {
      if (event.source !== window.parent || event.origin !== location.origin || event.data?.type !== "codedaptive:quota-router:reload") return;
      void overview.reload();
      window.dispatchEvent(new Event("quota-router-reload"));
    };
    window.addEventListener("message", receive);
    return () => window.removeEventListener("message", receive);
  }, [overview.reload]);
  useEffect(() => {
    document.documentElement.dataset.embedded = "true";
    document.documentElement.dataset.theme = route.theme;
    return () => { delete document.documentElement.dataset.embedded; };
  }, [route.theme]);
  const visible = overview.data && { ...overview.data, accounts: overview.data.accounts.filter(a => a.present && !a.disabled) };
  const props = { overview: visible, reloadOverview: overview.reload, now, search, provider: route.provider };
  return (
    <main className="embedded-content">
      {overview.error && <p role="alert" className="error-text">{overview.error.message}</p>}
      {route.page === "accounts" ? <>
        <input className="input" type="search" aria-label="Search accounts" placeholder="Search accounts" value={search} onChange={e => setSearch(e.target.value)} />
        <AccountsPage {...props} />
      </> : <UsagePage {...props} embedded />}
    </main>
  );
}
