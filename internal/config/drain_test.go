package config

import (
	"testing"
	"time"
)

func TestDrainSettingsRoundTrip(t *testing.T) {
	c := Default()
	c.Strategy = StrategyAdaptiveDrain
	next, err := DecodeJSONPatch(c, []byte(`{"drain_lookback":"3h","drain_horizon":"18h","drain_team_headroom":35}`))
	if err != nil || next.DrainLookback != 3*time.Hour || next.DrainHorizon != 18*time.Hour || next.DrainMaxWeight != 3 || next.DrainTeamHeadroom != 35 {
		t.Fatal(next, err)
	}
	for _, patch := range []string{`{"drain_max_weight":6}`, `{"drain_lookback":"0h"}`, `{"drain_smoothing":"0s"}`, `{"drain_min_priority":80,"drain_max_priority":20}`, `{"drain_team_headroom":80}`, `{"drain_provider":"unknown"}`, `{"schedule_across_priorities":false}`, `{"history_retention":"1h"}`, `{"client_routing":{"enabled":true}}`} {
		if _, err := DecodeJSONPatch(c, []byte(patch)); err == nil {
			t.Fatal("accepted", patch)
		}
	}
}
