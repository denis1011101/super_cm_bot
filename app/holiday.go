package app

import (
	"math/rand"
	"time"
)

type Holiday int

const (
	NoHoliday Holiday = iota
	Christmas
	NewYear
)

func HolidayAt(now time.Time) Holiday {
	switch {
	case now.Month() == time.December && (now.Day() == 24 || now.Day() == 25):
		return Christmas
	case now.Month() == time.December && now.Day() >= 26,
		now.Month() == time.January && now.Day() <= 2:
		return NewYear
	default:
		return NoHoliday
	}
}

func (h Holiday) SpinMultiplier() int {
	if h != NoHoliday && rand.Intn(3) != 0 {
		return rand.Intn(5) + 1
	}
	return 1
}
