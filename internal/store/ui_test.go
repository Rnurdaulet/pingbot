package store

import (
	"errors"
	"testing"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/config"
)

func TestCheckHistory(t *testing.T) {
	s := openTestStore(t)
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := range 6 {
		result, lat := 0, time.Duration(100+i*10)*time.Millisecond
		if i == 4 {
			result = 2
		}
		if err := s.RecordCheck("a", t0.Add(time.Duration(i)*30*time.Second), result, lat, 200, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordCheck("b", t0, 0, time.Millisecond, 200, ""); err != nil {
		t.Fatal(err)
	}

	buckets, err := s.CheckBuckets("a", t0, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(buckets) != 3 || buckets[2].Failed != 1 || buckets[0].Total != 2 || buckets[0].AvgLatency != 105 {
		t.Fatalf("buckets = %+v", buckets)
	}
	if buckets[2].AvgLatency != 150 { // the failed check's latency is excluded
		t.Fatalf("failed check counted in latency: %+v", buckets[2])
	}

	total, failed, err := s.CheckCounts("a", t0)
	if err != nil || total != 6 || failed != 1 {
		t.Fatalf("counts = %d/%d %v", total, failed, err)
	}
	recent, err := s.RecentChecks("a", 2)
	if err != nil || len(recent) != 2 || !recent[0].At.After(recent[1].At) {
		t.Fatalf("recent = %+v %v", recent, err)
	}

	n, err := s.PruneChecks(t0.Add(time.Minute))
	if err != nil || n != 3 { // a@0, a@30s, b@0
		t.Fatalf("pruned %d %v", n, err)
	}
}

func TestUITargetsRenameAndDelete(t *testing.T) {
	s := openTestStore(t)
	tg := config.Target{Name: "api", URL: "https://example.com/", Interval: config.Duration(time.Minute)}
	if err := s.SaveUITarget("", tg); err != nil {
		t.Fatal(err)
	}
	_ = s.SetStatus("api", "up", time.Now())
	_ = s.RecordCheck("api", time.Now(), 0, time.Millisecond, 200, "")

	tg.Name = "api-v2"
	if err := s.SaveUITarget("api", tg); err != nil {
		t.Fatal(err)
	}
	list, err := s.UITargets()
	if err != nil || len(list) != 1 || list[0].Target.Name != "api-v2" || list[0].Target.Interval.Std() != time.Minute {
		t.Fatalf("targets = %+v %v", list, err)
	}
	if rows, _ := s.RecentChecks("api-v2", 10); len(rows) != 1 {
		t.Fatal("history did not follow the rename")
	}

	if err := s.DeleteTargetData("api-v2"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.UITargets(); len(list) != 0 {
		t.Fatal("target not deleted")
	}
	if st, _ := s.Statuses(); len(st) != 0 {
		t.Fatal("status not deleted")
	}
}

func TestUsersSessionsSettings(t *testing.T) {
	s := openTestStore(t)
	u, err := s.CreateUser("admin", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser("admin", "x"); err == nil {
		t.Fatal("duplicate username accepted")
	}
	now := time.Now()
	if err := s.CreateSession("tok", u.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionUser("tok", now)
	if err != nil || got.Username != "admin" {
		t.Fatalf("session user = %+v %v", got, err)
	}
	if _, err := s.SessionUser("tok", now.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session: %v", err)
	}
	if err := s.DeleteUserSessions(u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser("tok", now); !errors.Is(err, ErrNotFound) {
		t.Fatal("session survived logout everywhere")
	}

	until := now.Add(time.Hour).UTC().Truncate(time.Millisecond)
	if err := s.SetMute(until); err != nil || !s.MuteUntil().Equal(until) {
		t.Fatalf("mute = %v %v", s.MuteUntil(), err)
	}
	_ = s.SetMute(time.Time{})
	if !s.MuteUntil().IsZero() {
		t.Fatal("mute not cleared")
	}
}
