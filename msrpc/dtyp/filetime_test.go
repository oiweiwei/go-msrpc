package dtyp

import (
	"testing"
	"time"
)

func TestFiletimeAsTime(t *testing.T) {
	const unixEpoch = 116_444_736_000_000_000 // FILETIME ticks
	for _, tt := range []struct {
		name  string
		ticks uint64
		want  time.Time
	}{
		{"zero", 0, time.Time{}},
		{"first tick", 1, time.Date(1601, 1, 1, 0, 0, 0, 100, time.UTC)},
		{"before Unix epoch", unixEpoch - 1, time.Unix(-1, 999_999_900).UTC()},
		{"Unix epoch", unixEpoch, time.Unix(0, 0).UTC()},
		{"one tick", unixEpoch + 1, time.Unix(0, 100).UTC()},
		{"half second", unixEpoch + 5_000_000, time.Unix(0, 500_000_000).UTC()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ft := Filetime{HighDateTime: uint32(tt.ticks >> 32), LowDateTime: uint32(tt.ticks)}
			if got := ft.AsTime(); got != tt.want {
				t.Errorf("AsTime() = %v, want %v", got, tt.want)
			}
		})
	}
}
