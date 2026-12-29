package main

import (
	"math"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestExtensionSounds(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	// Observe requests without initializing SDL or playing a sound on CI.
	a.win = &window{}
	p := &a.win.sounds
	p.cues = make(chan [2]int, 1)
	for _, name := range []string{"completion", "notification", "warning"} {
		p.next = time.Time{}
		request := map[string]string{"name": name}
		if m := askQuack(t, a, c, "ui.playSound", request); m.Error != nil {
			t.Fatal(m.Error)
		}
		select {
		case notes := <-p.cues:
			samples := soundSamples(notes)
			peak := 0.
			for _, s := range samples {
				peak = max(peak, math.Abs(float64(s)))
			}
			if !(peak > 0.05 && peak < 0.3) || samples[0] != 0 || len(samples) != soundRate*3/10 {
				t.Fatal(name, peak, len(samples))
			}
		default:
			t.Fatal("missing cue", name)
		}
		askQuack(t, a, c, "ui.playSound", request)
		if len(p.cues) != 0 {
			t.Fatal("repeated sound")
		}
	}
	if m := askQuack(t, a, c, "ui.playSound", map[string]string{"name": "file.wav"}); m.Error == nil || m.Error.Code != extbridge.InvalidArgument {
		t.Fatal(m)
	}
}
