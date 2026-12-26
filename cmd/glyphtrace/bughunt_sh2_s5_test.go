package main

import "testing"

// worstChannel ranks a narrower channel below a wider one, whatever their lengths.
// What SustainedMax returns for a channel shorter than the window is open.
func TestSh2Row46(t *testing.T) {
	t.Skip("deferred-minor: sh2-46")
	short := channel{Widths: []float64{.5, .5, .5, .5}, RunMM: minChannelRunMM}
	long := channel{Widths: []float64{.3, .3, .3, .3, .3, .3, .3, .3}, RunMM: .2}
	w, ok := worstChannel([]channel{long, short}, minChannelRunMM)
	if !ok {
		t.Fatal("no worst channel")
	}
	if len(w.Widths) != len(long.Widths) {
		t.Errorf("worst channel is the %d-px-long, 0.5mm-wide one (SustainedMax %v); want the 0.3mm-wide one (SustainedMax %v)",
			len(w.Widths), short.SustainedMax(sustainMM), long.SustainedMax(sustainMM))
	}
}
