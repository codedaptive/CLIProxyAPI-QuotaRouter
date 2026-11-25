# Gradual quota draining

In **Quota Router → Settings**, choose **Gradual drain (WRR)**. These settings
live in the existing plugin configuration; the main Config Panel should keep
**Weighted Round Robin**, **Session Affinity Routing**, and **Subagent session
affinity** enabled. The plugin performs its own dynamic WRR on handled requests.

| Setting | Initial value | Meaning |
|---|---:|---|
| `strategy` | `adaptive_drain` | Gradual drain selection |
| `drain_provider` | `claude` | Other providers retain reset-first |
| `drain_lookback` | `6h` | Recent observed quota burn; `3h` is also supported |
| `drain_horizon` | `24h` | Maximum advance window for drain boosts |
| `drain_smoothing` | `15m` | Smooth changes in target weight |
| `drain_max_weight` | `3` | Maximum multiplier on each account's base weight |
| `drain_min_priority` | `20` | Lowest ordinary tier allowed to receive drain traffic |
| `drain_max_priority` | `70` | Highest tier in the cross-priority drain pool |
| `drain_min_headroom` | `20` | Ultra/default placement preference, percent left |
| `drain_team_headroom` | `35` | Team placement preference, percent left |

Keep `schedule_across_priorities: true` and `affinity_enabled: true`. Existing
bindings survive settings reloads. The current separate client-routing policy
must remain disabled when using adaptive drain.

Team identification uses provider plan metadata or the existing
`client_routing.account_plans` map. For example:

```yaml
client_routing:
  enabled: false
  account_plans:
    claude-example-team.json: team_premium
    claude-example-personal.json: ultra
```

An account must meet the applicable headroom threshold in both the weekly and
five-hour window, when present, to be preferred for a new session or failover.
Existing sessions continue below the threshold. If none qualifies, the fullest
remaining accounts can still serve traffic. A protected last-resort priority
below 20 is used only after the ordinary accounts cannot serve the request.

Drain traffic can cross priorities 70 through 20. Priority 80 keeps precedence
while it has placement headroom; priority 15 never receives a drain promotion.
Within one tier, normal weights apply. A lower-tier account receives only its
extra drain weight so promotion starts gradually. Failovers do not receive the
drain bonus. Its destination is distributed using normal weights among safe
accounts in the best eligible tier.

The **Activity** explanations include multiplier, observed/required burn, and
placement weight. Account-switch bars show failover destinations in orange
shades. A **failover** is a request trying another account; a **rebind** changes
the session's saved account for subsequent requests. Counts are the recorded
scheduler decisions, not a count of cache rebuilds.

Opening the router inside the same-origin Management Center reuses the current
signed-in session. Standalone or cross-origin access still asks for a management
key. The handoff stays in memory and is restricted to this plugin's resource.

Rollback: choose `reset_first` in plugin settings. Restore the previous library
version and plugin configuration if rolling back the binary. No proxy restart is
needed when the host supports plugin hot replacement.


## Overview views and hot replacement

Release `1.1.0-minillm.9` adds `#/embed/usage` and `#/embed/accounts` views to
this plugin's declared HTML resource. Management Center uses those same page
components on Overview, with automatic height, shared sign-in and theme, and
collapsed by-account usage. Overview hides disabled and removed accounts.
Read-only timers fetch cached plugin data; provider refresh remains an explicit
action. Account labels show the email name and configured plan, with the auth
filename retained in details. The usage account table follows its provider tab.

From `1.1.0-minillm.8`, quiesce flushes state and releases its directory lock.
A failed host replacement can reconfigure the original instance, which reacquires
the lock while retaining its memory state. Retirement of an earlier library must
not block the replacement's writes. The hot-load smoke test asserts writable
persistence as well as registration. Libraries older than `.8` retain that lock
until unload; upgrading a running legacy instance requires an orderly unload
or a backed-up state-directory migration, not just a same-directory hot swap.
