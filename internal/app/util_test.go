package app

import (
	"testing"
	"time"
)

func TestCivilDaysBetweenUsesCalendarDates(t *testing.T) {
	standard := time.FixedZone("standard", -5*60*60)
	daylight := time.FixedZone("daylight", -4*60*60)
	tests := []struct {
		name string
		from time.Time
		to   time.Time
		want int64
	}{
		{
			name: "same day",
			from: time.Date(2026, time.March, 8, 0, 0, 0, 0, standard),
			to:   time.Date(2026, time.March, 8, 23, 59, 0, 0, standard),
			want: 0,
		},
		{
			name: "spring offset change",
			from: time.Date(2026, time.March, 7, 0, 0, 0, 0, standard),
			to:   time.Date(2026, time.March, 8, 0, 0, 0, 0, daylight),
			want: 1,
		},
		{
			name: "reverse across offset change",
			from: time.Date(2026, time.March, 8, 0, 0, 0, 0, daylight),
			to:   time.Date(2026, time.March, 7, 0, 0, 0, 0, standard),
			want: -1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := civilDaysBetween(test.from, test.to); got != test.want {
				t.Fatalf("civilDaysBetween(%s, %s) = %d, want %d",
					test.from, test.to, got, test.want)
			}
		})
	}
}
