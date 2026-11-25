package router

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kpatdev/quota-router/internal/config"
	"github.com/kpatdev/quota-router/internal/quota"
	"github.com/kpatdev/quota-router/internal/telemetry"
)

type drainState struct {
	At     time.Time
	Weight float64
}
type drainRate struct {
	At       time.Time
	Estimate telemetry.Estimate
}
type drainPool struct {
	At      time.Time
	Credits map[string]float64
}

// SetTelemetry connects the existing recorder; selection never polls upstream.
func (r *Router) SetTelemetry(rec *telemetry.Recorder) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.telemetry = rec
}
func (r *Router) drainProvider(provider string) bool {
	return r.cfg.DrainProvider == "all" || r.cfg.DrainProvider == normalizeProvider(provider)
}
func (r *Router) adaptive(provider string) bool {
	return r.cfg.Strategy == config.StrategyAdaptiveDrain && r.drainProvider(provider)
}
func baseWeight(c Candidate) float64 {
	if c.Weight < 0 || math.IsNaN(c.Weight) || math.IsInf(c.Weight, 0) {
		return 0
	}
	if c.Weight == 0 {
		return 1
	}
	return c.Weight
}
func (r *Router) headroomFloor(e *eval) float64 {
	plan := r.cfg.ClientRouting.AccountPlans[e.c.ID]
	if plan == "" {
		if a := r.accounts[e.c.ID]; a != nil {
			plan = a.PlanType
		}
	}
	if strings.Contains(strings.ToLower(plan), "team") {
		return r.cfg.DrainTeamHeadroom
	}
	return r.cfg.DrainMinHeadroom
}
func placementRoom(e *eval) float64 {
	room := e.assessment.Remaining
	if e.assessment.FiveHourUsed >= 0 {
		room = math.Min(room, 100-e.assessment.FiveHourUsed)
	}
	return math.Max(0, room)
}
func drainKey(id string, w *quota.Window) string {
	if w == nil || w.ResetsAt == nil {
		return id
	}
	return id + "|" + w.Key() + "|" + strconv.FormatInt(w.ResetsAt.Unix()/60, 10)
}
func (r *Router) burn(id string, w *quota.Window, now time.Time) telemetry.Estimate {
	if r.telemetry == nil || w == nil {
		return telemetry.Estimate{Status: "insufficient_data"}
	}
	key := drainKey(id, w)
	if v, ok := r.drainRates[key]; ok && now.Sub(v.At) < time.Minute {
		return v.Estimate
	}
	estimate := r.telemetry.BurnOver(id, w.Key(), now, w.UsedPercent, w.ResetsAt, r.cfg.DrainLookback)
	if len(r.drainRates) > 4096 {
		r.drainRates = map[string]drainRate{}
	}
	r.drainRates[key] = drainRate{now, estimate}
	return estimate
}

// drainTarget is a bounded proportional controller. Existing bound traffic is
// included in the quota slope, so meeting the required pace removes the boost.
func (r *Router) drainTarget(e *eval, peers []*eval, now time.Time) (float64, string) {
	w := e.assessment.Applicable
	if w == nil || w.ResetsAt == nil {
		return 1, "no reset estimate"
	}
	hours := w.ResetsAt.Sub(now).Hours()
	horizon := r.cfg.DrainHorizon.Hours()
	if hours <= 0 || hours >= horizon {
		return 1, "outside drain horizon"
	}
	if e.c.Priority < r.cfg.DrainMinPriority || e.c.Priority > r.cfg.DrainMaxPriority {
		return 1, "protected priority tier"
	}
	if placementRoom(e) < r.headroomFloor(e) {
		return 1, "headroom reserved for existing sessions"
	}
	est := r.burn(e.c.ID, w, now)
	if est.Status == "insufficient_data" {
		return 1, "waiting for quota history"
	}
	rate := est.RatePerHour
	// A genuinely idle account can use observed peers of the same class/tier.
	// Never transfer a percentage rate between different plan classes.
	if est.Status == "idle" {
		var sum float64
		n := 0
		for _, p := range peers {
			if p.c.ID == e.c.ID || p.c.Priority != e.c.Priority || (p.assessment.FiveHourUsed >= 0) != (e.assessment.FiveHourUsed >= 0) {
				continue
			}
			pw := p.assessment.Applicable
			if pw == nil || pw.Key() != w.Key() {
				continue
			}
			pe := r.burn(p.c.ID, pw, now)
			if pe.Status == "ok" {
				sum += pe.RatePerHour
				n++
			}
		}
		if n == 0 {
			return 1, "idle; no comparable recent burn"
		}
		rate = sum / float64(n)
	}
	remaining := w.RemainingPercent()
	required := remaining / math.Max(hours, 1.0/60)
	if rate >= required {
		return 1, fmt.Sprintf("on pace: %.2f%%/h, need %.2f%%/h", rate, required)
	}
	// A small buffer starts a gradual ramp before the latest possible start.
	start := math.Min(horizon, 1.2*remaining/math.Max(rate, 0.01))
	if hours >= start {
		return 1, "not yet in calculated drain window"
	}
	ramp := 1 - hours/start
	deficit := math.Max(0, math.Min(1, 1-rate/required))
	headroom := 1.0
	if e.assessment.FiveHourUsed >= 0 {
		headroom = math.Min(1, math.Max(0, (100-e.assessment.FiveHourUsed-r.headroomFloor(e))/math.Max(1, 100-r.headroomFloor(e))))
		// Reduce the boost when the current five-hour budget is projected to run
		// out before its reset. Exhausted windows are already ineligible.
		if a := r.accounts[e.c.ID]; a != nil {
			if fw, ok := a.Snapshot.Window("five_hour"); ok && fw.ResetsAt != nil {
				fe := r.burn(e.c.ID, &fw, now)
				span := math.Min(hours, fw.ResetsAt.Sub(now).Hours())
				if fe.Status == "ok" && span > 0 {
					headroom *= math.Min(1, fw.RemainingPercent()/math.Max(0.01, fe.RatePerHour*span))
				}
			}
		}
	}
	target := 1 + (r.cfg.DrainMaxWeight-1)*ramp*deficit*headroom
	return target, fmt.Sprintf("drain: %.1f%% left, %.1fh to reset, %.2f%%/h vs %.2f%%/h needed", remaining, hours, rate, required)
}

func (r *Router) multiplier(e *eval, peers []*eval, now time.Time) (float64, string) {
	target, reason := r.drainTarget(e, peers, now)
	// Gates take effect immediately: smoothing must not carry a boost over a
	// reset, into a protected tier, or below the placement headroom floor.
	if target == 1 && (placementRoom(e) < r.headroomFloor(e) || e.c.Priority < r.cfg.DrainMinPriority || e.c.Priority > r.cfg.DrainMaxPriority || e.assessment.Applicable == nil || e.assessment.Applicable.ResetsAt == nil || e.assessment.Applicable.ResetsAt.Sub(now) >= r.cfg.DrainHorizon) {
		return 1, reason
	}
	key := drainKey(e.c.ID, e.assessment.Applicable)
	previous, ok := r.drainStates[key]
	if !ok {
		return 1, reason
	}
	elapsed := math.Max(0, now.Sub(previous.At).Seconds())
	weight := previous.Weight + (target-previous.Weight)*(1-math.Exp(-elapsed/r.cfg.DrainSmoothing.Seconds()))
	return math.Max(1, math.Min(r.cfg.DrainMaxWeight, weight)), reason
}

func (r *Router) rankDrain(order []*eval, now time.Time) []Ranked {
	var out []Ranked
	for _, e := range order {
		if !e.rankable || baseWeight(e.c) == 0 {
			continue
		}
		multiplier, reason := r.multiplier(e, order, now)
		weight := baseWeight(e.c) * multiplier
		out = append(out, Ranked{AuthID: e.c.ID, Weight: weight, Score: weight, State: string(e.assessment.State), Reason: fmt.Sprintf("weight %.2f (%.2fx); %s", weight, multiplier, reason)})
	}
	byID := map[string]*eval{}
	for _, e := range order {
		byID[e.c.ID] = e
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := byID[out[i].AuthID], byID[out[j].AuthID]
		if a.c.Priority != b.c.Priority {
			return a.c.Priority > b.c.Priority
		}
		return a.c.ID < b.c.ID
	})
	return out
}

// chooseDrain uses smooth weighted round robin for NEW placements only. Pinned,
// inherited and usable bound sessions have already returned from Pick. Lower
// priority accounts enter with only their incremental drain weight, avoiding a
// sudden full baseline share on the first positive boost.
func (r *Router) chooseDrain(order []*eval, ranked []Ranked, exclude string, req PickRequest, advance bool) (string, bool) {
	now := r.now()
	byID := map[string]*eval{}
	for _, e := range order {
		byID[e.c.ID] = e
	}
	var pool []Ranked
	top := -1001
	for _, rk := range ranked {
		if rk.AuthID != exclude && byID[rk.AuthID] != nil {
			top = max(top, byID[rk.AuthID].c.Priority)
		}
	}
	for _, rk := range ranked {
		e := byID[rk.AuthID]
		if rk.AuthID == exclude || e == nil {
			continue
		}
		// Reserve tiers below the configured range cannot be promoted merely
		// by the soft headroom preference. Dedicated high tiers may fall back
		// for new placements when they lack headroom, while bindings stay put.
		if e.c.Priority == top || (top >= r.cfg.DrainMinPriority && e.c.Priority >= r.cfg.DrainMinPriority) {
			pool = append(pool, rk)
		}
	}
	if len(pool) == 0 {
		return r.choose(order, ranked, exclude)
	}
	// Skip near-empty accounts before selecting a tier. This allows a safe
	// lower ordinary tier to absorb failover, instead of a cache-rebuild cascade.
	var safe []Ranked
	for _, rk := range pool {
		if placementRoom(byID[rk.AuthID]) >= r.headroomFloor(byID[rk.AuthID]) {
			safe = append(safe, rk)
		}
	}
	lowRoom := len(safe) == 0
	if !lowRoom {
		pool = safe
	} else {
		// Last resort: choose the fullest of the remaining accounts, with a small
		// band to spread arrivals across similarly sized remainders.
		best := 0.0
		for _, rk := range pool {
			best = math.Max(best, placementRoom(byID[rk.AuthID]))
		}
		kept := pool[:0]
		for _, rk := range pool {
			if placementRoom(byID[rk.AuthID]) >= 0.8*best {
				kept = append(kept, rk)
			}
		}
		pool = kept
	}
	top = -1001
	for _, rk := range pool {
		top = max(top, byID[rk.AuthID].c.Priority)
	}
	weights := map[string]float64{}
	for _, rk := range pool {
		e := byID[rk.AuthID]
		weight := rk.Weight
		if exclude != "" || lowRoom {
			weight = baseWeight(e.c)
		} // Never amplify a failover storm with drain preference.
		if e.c.Priority < top {
			if top > r.cfg.DrainMaxPriority || e.c.Priority < r.cfg.DrainMinPriority || e.c.Priority > r.cfg.DrainMaxPriority {
				weight = 0
			} else {
				weight -= baseWeight(e.c)
			}
		}
		if weight > 0 {
			weights[rk.AuthID] = weight
		}
	}
	if advance {
		if len(r.drainStates) > 4096 {
			r.drainStates = map[string]drainState{}
		}
		for _, rk := range ranked {
			e := byID[rk.AuthID]
			if e != nil && baseWeight(e.c) > 0 {
				r.drainStates[drainKey(e.c.ID, e.assessment.Applicable)] = drainState{now, rk.Weight / baseWeight(e.c)}
			}
		}
	}
	for i := range ranked {
		ranked[i].Weight = weights[ranked[i].AuthID]
		ranked[i].Reason += fmt.Sprintf("; placement weight %.2f", ranked[i].Weight)
	}
	key := normalizeProvider(req.Provider) + "|" + req.Model
	state := r.drainPools[key]
	credits := map[string]float64{}
	if state != nil {
		for id, c := range state.Credits {
			if _, ok := weights[id]; ok {
				credits[id] = c
			}
		}
	}
	// Reset credits on pool membership changes; a recovered account must not
	// inherit accumulated debt or receive a burst of catch-up assignments.
	if state != nil && len(credits) != len(state.Credits) {
		credits = map[string]float64{}
	}
	for id := range weights {
		if state != nil {
			if _, ok := state.Credits[id]; !ok {
				credits = map[string]float64{}
				break
			}
		}
	}
	ids := make([]string, 0, len(weights))
	for id := range weights {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	chosen := ""
	total := 0.0
	for _, id := range ids {
		credits[id] += weights[id]
		total += weights[id]
		if chosen == "" || credits[id] > credits[chosen] {
			chosen = id
		}
	}
	if chosen == "" {
		return r.choose(order, ranked, exclude)
	}
	credits[chosen] -= total
	if advance {
		if len(r.drainPools) >= 1024 && state == nil {
			oldest := ""
			var at time.Time
			for k, p := range r.drainPools {
				if oldest == "" || p.At.Before(at) {
					oldest, at = k, p.At
				}
			}
			delete(r.drainPools, oldest)
		}
		r.drainPools[key] = &drainPool{now, credits}
	}
	return chosen, lowRoom
}
