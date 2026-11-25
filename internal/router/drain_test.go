package router

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/kpatdev/quota-router/internal/config"
	"github.com/kpatdev/quota-router/internal/session"
	"github.com/kpatdev/quota-router/internal/telemetry"
)

func drainHarness(t *testing.T) *harness {
	h := newHarness(t, func(c *config.Config) { c.Strategy = config.StrategyAdaptiveDrain; c.NewSessionMinRemaining = 0 })
	h.r.SetTelemetry(telemetry.New(168 * time.Hour))
	return h
}
func drainCandidate(id string, priority int) Candidate {
	return Candidate{ID: id, Provider: "claude", Priority: priority, Weight: 1}
}
func drainRequest(candidates ...Candidate) PickRequest {
	return PickRequest{Provider: "claude", Model: "claude-opus-5-5", Candidates: candidates}
}
func (h *harness) drainHistory(id string, used, rate float64, reset time.Duration) {
	h.poll(id, weekly(used, reset))
	at := h.now.Add(reset)
	h.r.telemetry.Quota(h.now.Add(-6*time.Hour), id, "weekly", used-6*rate, &at)
	h.r.telemetry.Quota(h.now, id, "weekly", used, &at)
}
func TestDrainEqualAccountsSpreadAndKeepAffinity(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "A", "B", "C")
	for _, id := range []string{"A", "B", "C"} {
		h.poll(id, weekly(10, 72*time.Hour))
	}
	req := drainRequest(drainCandidate("A", 70), drainCandidate("B", 70), drainCandidate("C", 70))
	counts := map[string]int{}
	for i := 0; i < 300; i++ {
		req.Session, req.HasSession = session.FromRequest(claudeSession(fmt.Sprint(i)), nil)
		d := h.r.Pick(req)
		counts[d.AuthID]++
		for j := 0; j < 3; j++ {
			if repeat := h.r.Pick(req); repeat.AuthID != d.AuthID {
				t.Fatal("affinity moved", repeat)
			}
		}
	}
	for _, id := range []string{"A", "B", "C"} {
		if counts[id] != 100 {
			t.Fatal(counts)
		}
	}
}
func TestDrainCrossPriorityIsGradualAndProtected(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "team", "ultra", "peter", "bob")
	h.drainHistory("team", 30, 1, 72*time.Hour)
	h.drainHistory("ultra", 30, 1, 2*time.Hour)
	h.drainHistory("peter", 30, 1, time.Hour)
	h.drainHistory("bob", 30, 1, time.Hour)
	req := drainRequest(drainCandidate("team", 70), drainCandidate("ultra", 20), drainCandidate("bob", 15))
	// Initial transition must not suddenly give a lower tier a full baseline share.
	if d := h.r.Pick(req); d.AuthID != "team" {
		t.Fatal(d)
	}
	e := h.r.evaluate(req.Candidates[1], req.Model, h.now)
	target, _ := h.r.drainTarget(e, []*eval{e}, h.now)
	if target <= 1 || target > 3 {
		t.Fatal(target)
	}
	h.r.drainStates[drainKey("ultra", e.assessment.Applicable)] = drainState{h.now, target}
	counts := map[string]int{}
	for i := 0; i < 600; i++ {
		counts[h.r.Pick(req).AuthID]++
	}
	if counts["ultra"] < 300 || counts["ultra"] > 400 || counts["team"] < 200 || counts["bob"] != 0 {
		t.Fatal(counts)
	}
	req.Candidates = append(req.Candidates, drainCandidate("peter", 80))
	for i := 0; i < 20; i++ {
		if d := h.r.Pick(req); d.AuthID != "peter" {
			t.Fatal("dedicated tier overridden", d)
		}
	}
}
func TestDrainThresholdsAvoidCacheCascade(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "team", "ultra", "reserve", "dead")
	h.r.cfg.ClientRouting.AccountPlans["team"] = "team_premium"
	h.poll("team", weekly(70, 2*time.Hour), fiveHour(10, 2*time.Hour))   // 30% < Team 35%
	h.poll("ultra", weekly(75, 72*time.Hour), fiveHour(50, 2*time.Hour)) // 25% > Ultra 20%
	h.poll("reserve", weekly(0, 2*time.Hour))
	req := drainRequest(drainCandidate("team", 70), drainCandidate("ultra", 60), drainCandidate("reserve", 15))
	if d := h.r.Pick(req); d.AuthID != "ultra" {
		t.Fatal("placed new work on small Team remainder", d)
	}
	// An established session keeps its usable Team account below the placement floor.
	req.Session, req.HasSession = session.FromRequest(claudeSession("bound"), nil)
	h.r.bind("claude", req, "team", "test", h.now)
	if d := h.r.Pick(req); d.AuthID != "team" || d.Outcome != OutcomeAffinity {
		t.Fatal(d)
	}
	// When that account exhausts, avoid the next nearly empty account too.
	h.poll("team", weekly(100, 2*time.Hour))
	h.poll("dead", weekly(90, 2*time.Hour))
	req.Candidates = append(req.Candidates, drainCandidate("dead", 70))
	if d := h.r.Pick(req); d.AuthID != "ultra" {
		t.Fatal("failover cascade", d)
	}
	// Five-hour headroom is checked independently of weekly quota.
	h.poll("ultra", weekly(10, 72*time.Hour), fiveHour(90, 2*time.Hour))
	h.poll("dead", weekly(60, 2*time.Hour), fiveHour(10, 2*time.Hour))
	req.Session, req.HasSession = session.FromRequest(claudeSession("new-after-failover"), nil)
	if d := h.r.Pick(req); d.AuthID != "dead" {
		t.Fatal("ignored five-hour headroom", d)
	}
}
func TestDrainFallbackKeepsLastQuotaUsable(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "A", "B")
	h.poll("A", weekly(90, 2*time.Hour))
	h.poll("B", weekly(85, 2*time.Hour))
	req := drainRequest(drainCandidate("A", 70), drainCandidate("B", 60))
	if d := h.r.Pick(req); d.AuthID != "B" || !d.Fallback {
		t.Fatal(d)
	}
	h.poll("B", weekly(100, 2*time.Hour))
	if d := h.r.Pick(req); d.AuthID != "A" {
		t.Fatal(d)
	}
}
func TestDrainTargetsAndSmoothing(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "A", "B")
	h.drainHistory("A", 30, 1, 2*time.Hour)
	h.drainHistory("B", 30, 1, 72*time.Hour)
	req := drainRequest(drainCandidate("A", 70), drainCandidate("B", 70))
	a := h.r.evaluate(req.Candidates[0], req.Model, h.now)
	target, _ := h.r.drainTarget(a, []*eval{a}, h.now)
	h.r.drainStates[drainKey("A", a.assessment.Applicable)] = drainState{h.now.Add(-15 * time.Minute), 1}
	weight, _ := h.r.multiplier(a, []*eval{a}, h.now)
	if weight <= 1 || weight >= target {
		t.Fatal(weight, target)
	}
	// A faster actual burn from existing sessions takes away the boost.
	h.r.telemetry = telemetry.New(168 * time.Hour)
	h.r.drainRates = map[string]drainRate{}
	reset := h.now.Add(2 * time.Hour)
	h.r.telemetry.Quota(h.now.Add(-time.Hour), "A", "weekly", 0, &reset)
	h.r.telemetry.Quota(h.now, "A", "weekly", 60, &reset)
	h.poll("A", weekly(60, 2*time.Hour))
	a = h.r.evaluate(req.Candidates[0], req.Model, h.now)
	if got, _ := h.r.drainTarget(a, []*eval{a}, h.now); got != 1 {
		t.Fatal("on pace still boosted", got)
	}
}
func TestDrainPreviewDoesNotAdvanceWRR(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "A", "B")
	for _, id := range []string{"A", "B"} {
		h.poll(id, weekly(10, 72*time.Hour))
	}
	req := drainRequest(drainCandidate("A", 70), drainCandidate("B", 70))
	h.r.Pick(req)
	var order []*eval
	for _, c := range req.Candidates {
		order = append(order, h.r.evaluate(c, req.Model, h.now))
	}
	ranked := h.r.rankDrain(order, h.now)
	for i := 0; i < 10; i++ {
		id, _ := h.r.chooseDrain(order, ranked, "", req, false)
		if id != "B" {
			t.Fatal(id)
		}
	}
	if d := h.r.Pick(req); d.AuthID != "B" {
		t.Fatal(d)
	}
}
func TestDrainConfiguredBaseWeights(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "A", "B")
	h.poll("A", weekly(10, 72*time.Hour))
	h.poll("B", weekly(10, 72*time.Hour))
	a, b := drainCandidate("A", 70), drainCandidate("B", 70)
	a.Weight = 3
	req := drainRequest(a, b)
	counts := map[string]int{}
	for i := 0; i < 400; i++ {
		counts[h.r.Pick(req).AuthID]++
	}
	if math.Abs(float64(counts["A"]-300)) > 1 {
		t.Fatal(counts)
	}
}
func TestDrainDoesNotChangeCodex(t *testing.T) {
	h := drainHarness(t)
	h.roster("codex", "A", "B")
	h.poll("A", weekly(20, 48*time.Hour))
	h.poll("B", weekly(20, 24*time.Hour))
	for i := 0; i < 5; i++ {
		if d := h.pick("codex", "gpt", nil, "A", "B"); d.AuthID != "B" {
			t.Fatal(d)
		}
	}
}

func TestDrainDedicatedTierHeadroomAndReserve(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "peter", "team", "bob")
	h.r.cfg.ClientRouting.AccountPlans["peter"] = "team_premium"
	h.r.cfg.ClientRouting.AccountPlans["team"] = "team_premium"
	h.poll("peter", weekly(70, 48*time.Hour))
	h.poll("team", weekly(10, 48*time.Hour))
	h.poll("bob", weekly(0, time.Hour))
	req := drainRequest(drainCandidate("peter", 80), drainCandidate("team", 70), drainCandidate("bob", 15))
	if d := h.r.Pick(req); d.AuthID != "team" {
		t.Fatal("dedicated low-room tier should allow safe new placement", d)
	}
	h.poll("team", weekly(90, 48*time.Hour))
	for i := 0; i < 10; i++ {
		if d := h.r.Pick(req); d.AuthID == "bob" {
			t.Fatal("reserve promoted by soft threshold", d)
		}
	}
	h.poll("peter", weekly(100, 48*time.Hour))
	h.poll("team", weekly(100, 48*time.Hour))
	if d := h.r.Pick(req); d.AuthID != "bob" {
		t.Fatal("reserve unavailable as last resort", d)
	}
}
func TestDrainIdlePeerAndFiveHourPressure(t *testing.T) {
	h := drainHarness(t)
	h.roster("claude", "A", "B")
	h.drainHistory("A", 40, 0, 4*time.Hour)
	h.drainHistory("B", 40, 2, 72*time.Hour)
	req := drainRequest(drainCandidate("A", 60), drainCandidate("B", 60))
	a, b := h.r.evaluate(req.Candidates[0], req.Model, h.now), h.r.evaluate(req.Candidates[1], req.Model, h.now)
	if target, _ := h.r.drainTarget(a, []*eval{a, b}, h.now); target <= 1 {
		t.Fatal("idle peer fallback missing", target)
	}
	b.c.Priority = 70
	if target, _ := h.r.drainTarget(a, []*eval{a, b}, h.now); target != 1 {
		t.Fatal("used different class as peer", target)
	}
	h.poll("A", weekly(40, 4*time.Hour), fiveHour(75, 3*time.Hour))
	a = h.r.evaluate(req.Candidates[0], req.Model, h.now)
	b.c.Priority = 60
	// Peer fallback requires equivalent five-hour class too.
	b.assessment.FiveHourUsed = 10
	target, _ := h.r.drainTarget(a, []*eval{a, b}, h.now)
	if target <= 1 || target > 1.15 {
		t.Fatal("five-hour pressure did not dampen boost", target)
	}
}
func TestDrainWeeklyReserveStillApplies(t *testing.T) {
	h := drainHarness(t)
	h.r.cfg.MaxWeeklyReserve.Enabled = true
	h.r.cfg.ClientRouting.AccountPlans["ultra"] = "ultra"
	h.roster("claude", "team", "ultra")
	h.poll("team", weekly(20, 72*time.Hour))
	h.poll("ultra", weekly(95, 48*time.Hour))
	req := drainRequest(drainCandidate("team", 70), drainCandidate("ultra", 60))
	if d := h.r.Pick(req); d.AuthID != "team" {
		t.Fatal(d)
	}
	h.poll("team", weekly(100, 72*time.Hour))
	if d := h.r.Pick(req); d.AuthID != "ultra" || d.Cause != "weekly_reserve_last_available" {
		t.Fatal(d)
	}
}

func TestAccountViewShowsConfiguredPlanWhenClientRoutingDisabled(t *testing.T) {
	h := newHarness(t, func(c *config.Config) {
		c.ClientRouting.Enabled = false
		c.ClientRouting.AccountPlans = map[string]string{"A": "ultra", "B": "team_premium"}
	})
	h.roster("claude", "A", "B")
	h.r.accounts["A"].PlanType = "max"
	for _, a := range h.r.Accounts() {
		if a.Plan != h.r.cfg.ClientRouting.AccountPlans[a.ID] {
			t.Fatalf("wrong plan: %+v", a)
		}
	}
}
