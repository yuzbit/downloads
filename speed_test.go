package main

import (
	"testing"
	"time"
)

func TestSpeedOpen(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.Local) }
	night := Speed{Hours: true, From: "23:00", To: "07:00"}
	day := Speed{Hours: true, From: "09:00", To: "17:30"}
	for _, c := range []struct {
		s    Speed
		h, m int
		want bool
	}{
		{Speed{}, 12, 0, true},
		{night, 23, 0, true}, {night, 2, 0, true}, {night, 7, 0, false}, {night, 12, 0, false},
		{day, 9, 0, true}, {day, 17, 29, true}, {day, 17, 30, false}, {day, 8, 59, false},
		{Speed{Hours: true, From: "08:00", To: "08:00"}, 3, 0, true},
	} {
		if got := c.s.open(at(c.h, c.m)); got != c.want {
			t.Errorf("%+v at %02d:%02d = %v, want %v", c.s, c.h, c.m, got, c.want)
		}
	}
}
