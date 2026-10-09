package api

import "testing"

func TestPlaybackWindow(t *testing.T) {
	tests := []struct {
		name                         string
		first, last, prevEnd, nextSt int32
		wantStart, wantEnd           int32
	}{
		{"wide gaps use the caps", 5000, 8000, 3000, 10000, 4850, 8200},
		{"narrow gaps split at the midpoint", 5000, 8000, 4900, 8100, 4950, 8050},
		{"touching neighbours get no pad", 5000, 8000, 5000, 8000, 5000, 8000},
		{"overlapping neighbours get no pad", 5000, 8000, 5100, 7900, 5000, 8000},
		{"no neighbours use the caps", 5000, 8000, -1, -1, 4850, 8200},
		{"track start clamps to zero", 100, 3000, -1, 4000, 0, 3200},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			start, end := playbackWindow(tc.first, tc.last, tc.prevEnd, tc.nextSt)
			if start != tc.wantStart || end != tc.wantEnd {
				t.Fatalf("playbackWindow(%d,%d,%d,%d) = (%d,%d), want (%d,%d)",
					tc.first, tc.last, tc.prevEnd, tc.nextSt, start, end, tc.wantStart, tc.wantEnd)
			}
		})
	}
}
