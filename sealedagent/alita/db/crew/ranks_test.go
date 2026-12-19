//go:build testtools

package crew

import "testing"

func TestHarbourRanks_AtLeast10AndProgressive(t *testing.T) {
	t.Parallel()

	if len(HarbourRanks) < 10 {
		t.Fatalf("expected at least 10 HarbourRanks, got %d", len(HarbourRanks))
	}
	for i := 1; i < len(HarbourRanks); i++ {
		if HarbourRanks[i].Level != HarbourRanks[i-1].Level+1 {
			t.Fatalf("rank levels not sequential at index %d", i)
		}
		if HarbourRanks[i].MinPoints <= HarbourRanks[i-1].MinPoints {
			t.Fatalf("rank MinPoints not strictly increasing at index %d", i)
		}
	}

	r0 := ComputeRank(0)
	if r0.Level != 1 || r0.Title != "Landlubber" || r0.MaxRank {
		t.Fatalf("unexpected rank at 0 pts: %+v", r0)
	}

	rMid := ComputeRank(2500)
	if rMid.Level != 8 || rMid.Title != "First Mate" || rMid.NextTitle != "Harbour Captain" {
		t.Fatalf("unexpected rank at 2500 pts: %+v", rMid)
	}

	rMax := ComputeRank(9999)
	if rMax.Level != 10 || !rMax.MaxRank || rMax.ProgressPct != 100 {
		t.Fatalf("unexpected rank at 9999 pts: %+v", rMax)
	}
}
