package engine

import "testing"

func TestEstimateHistoryEntryBytes(t *testing.T) {
	raw30, agg30, tot30 := EstimateHistoryEntryBytes(60, 30)
	if raw30 <= 0 || agg30 <= 0 || tot30 != raw30+agg30 {
		t.Fatalf("unexpected 60s/30d estimate: raw=%d agg=%d total=%d", raw30, agg30, tot30)
	}
	if tot30 < 3*1024*1024 || tot30 > 8*1024*1024 {
		t.Fatalf("60s/30d total out of expected 3-8 MB range: %d", tot30)
	}

	_, _, tot15y := EstimateHistoryEntryBytes(15, 365)
	if tot15y <= tot30 {
		t.Fatalf("expected 15s/365d (%d) > 60s/30d (%d)", tot15y, tot30)
	}

	_, _, tot5y := EstimateHistoryEntryBytes(5, 365)
	if tot5y <= tot15y {
		t.Fatalf("expected 5s/365d (%d) > 15s/365d (%d)", tot5y, tot15y)
	}
}
