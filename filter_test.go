package main

import "testing"

func TestFilter(t *testing.T) {
	m := defaultFilter.matcher()
	for _, c := range []struct {
		h    Hit
		hide bool
	}{
		{Hit{Name: "Ubuntu 26.04 Desktop amd64"}, false},
		{Hit{Name: "Java Programming Course"}, false},
		{Hit{Name: "[JAV] something 1080p"}, true},
		{Hit{Name: "JAV-123 uncut"}, true},
		{Hit{Name: "Some.Movie.2024.XXX.1080p"}, true},
		{Hit{Name: "某某 无码 合集"}, true},
		{Hit{Name: "猎奇视频合集"}, true},
		{Hit{Name: "Sex Education S01"}, false},
		{Hit{Name: "Ordinary title", Cats: []int{6010}}, true},
		{Hit{Name: "Ordinary title", Cats: []int{2000, 2040}}, false},
		{Hit{Name: "Al Gore An Inconvenient Truth"}, true}, // whole word: names can be caught too
	} {
		if got := m.hides(c.h); got != c.hide {
			t.Errorf("%q cats %v: hides %v, want %v", c.h.Name, c.h.Cats, got, c.hide)
		}
	}
	off := Filter{Words: []string{"cam", "枪战"}}.matcher()
	if off.hides(Hit{Name: "XXX title"}) || off.hides(Hit{Name: "x", Cats: []int{6000}}) {
		t.Error("adult hidden while off")
	}
	if !off.hides(Hit{Name: "New.Movie.CAM.x264"}) || !off.hides(Hit{Name: "警匪枪战片"}) || off.hides(Hit{Name: "Camera guide"}) {
		t.Error("own words")
	}
}
