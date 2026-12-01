package config

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestMaxReserveDefaultsValidationAndPatch(t *testing.T) {
	c, err := Decode([]byte("max_weekly_reserve: {enabled: true}"))
	if err != nil || !c.MaxWeeklyReserve.Enabled || c.MaxWeeklyReserve.RemainingPercent != 10 || c.MaxWeeklyReserve.ReleaseBefore != 24*time.Hour {
		t.Fatalf("%+v %v", c.MaxWeeklyReserve, err)
	}
	next, err := DecodeJSONPatch(c, []byte(`{"strategy":"balanced"}`))
	if err != nil || !reflect.DeepEqual(next.MaxWeeklyReserve.public(), c.MaxWeeklyReserve.public()) {
		t.Fatalf("patch lost reserve: %v", err)
	}
	if Default().MaxWeeklyReserve.Enabled {
		t.Fatal("must be opt in")
	}
	for _, raw := range []string{
		"max_weekly_reserve: {account_ids: [bob, bob]}",
		"max_weekly_reserve: {account_ids: ['']}",
		"max_weekly_reserve: {account_ids: [' bob']}",
		"max_weekly_reserve: {remaining_percent: -1}",
		"max_weekly_reserve: {remaining_percent: 100}",
		"max_weekly_reserve: {remaining_percent: .nan}",
		"max_weekly_reserve: {release_before: 0s}",
		"max_weekly_reserve: {release_before: 169h}",
		"max_weekly_reserve: {enabled: true}\nschedule_across_priorities: false",
	} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestMaxReserveAccountScopeSurvivesPatch(t *testing.T) {
	c, err := Decode([]byte("max_weekly_reserve: {enabled: true, account_ids: [personal-bob]}"))
	if err != nil {
		t.Fatal(err)
	}
	next, err := DecodeJSONPatch(c, []byte(`{"strategy":"balanced"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(next.MaxWeeklyReserve.AccountIDs, []string{"personal-bob"}) || next.MaxWeeklyReserve.RemainingPercent != 10 {
		t.Fatalf("scope lost: %+v", next.MaxWeeklyReserve)
	}
	raw, err := json.Marshal(next.Public())
	if err != nil {
		t.Fatal(err)
	}
	exported, err := DecodeJSONPatch(Default(), raw)
	if err != nil || !reflect.DeepEqual(exported.MaxWeeklyReserve.public(), next.MaxWeeklyReserve.public()) {
		t.Fatalf("export lost scope: %+v %v", exported.MaxWeeklyReserve, err)
	}
}
