# 9. Gradual drain and placement headroom

Date: 2026-11-25. Status: implemented in the Codedaptive fork.

`adaptive_drain` uses smooth weighted round robin for new placements. Existing
usable session bindings and inherited/pinned continuations retain their account.
The policy defaults to Claude only; Codex retains reset-first selection.

The ordinary highest-priority eligible tier has its configured base weights
(default 1). Accounts inside the configurable drain priority range may join
from a lower tier with only their incremental drain weight. This makes entry
gradual rather than granting an immediate full share. Higher dedicated tiers
and lower reserve tiers are excluded from this cross-tier promotion.

Quota slopes include all recent traffic, including bound sessions. The recorder
fits quota percentage against time over six hours (configurable), splitting
at resets and counter decreases. Rates are cached for one minute in the router;
there are no added network polls. A successful idle estimate may borrow a rate
from an active account in the same priority tier and window class. Missing
history does not generate an unbounded urgency score.

Within the 24-hour horizon, required pace is remaining percent / hours to reset.
If measured pace already meets that target, the target multiplier is 1. Otherwise,
the multiplier rises with time urgency and the relative pace deficit, capped at
3. A 15-minute exponential smoothing interval softens adjustments. Five-hour
headroom and projected exhaustion before that window's reset dampen the boost;
this is a controller using actual quota observations, not a full simulation of
all future five-hour windows. Affinity and demand mean draining is not guaranteed.

New placements prefer 20% headroom in every applicable window; Team plans prefer
35%. Plan identity comes from provider metadata or the existing explicit
`client_routing.account_plans` mapping, which also works while client routing is
disabled. Thresholds are soft: if no ordinary account qualifies, the fullest
remaining ordinary candidates can still serve requests. Dedicated tiers can
fall back for a new placement below their threshold. Reserve tiers below the
drain range are not promoted just because of a headroom preference.

Failover placements use base WRR weights, not drain boosts. This prevents an
expiring account from attracting an entire cache-rebuild wave. Weekly reserve
eligibility remains authoritative, including its last-available exception.
A headroom threshold cannot guarantee a quota floor with in-flight requests.

The plugin owns these decisions rather than competing with host WRR. Host WRR
remains the fallback for unhandled traffic. Plugin settings and diagnostics
expose the weights; CPA's main routing selector remains weighted-round-robin.
The new policy is opt-in and does not change the upstream default reset_first.
