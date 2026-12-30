package main

/*
#define SDL_MAIN_HANDLED
#include <SDL3/SDL.h>
*/
import "C"

import (
	"math"
	"math/rand/v2"
	"time"
	"unsafe"
)

type attackCue int

const (
	cock attackCue = iota
	shot
	shatter
	ricochet
	collapse
	quack
)

type attackSound struct {
	cue attackCue
	pan float64
}

func (g *attack) sound(c attackCue, x float64) {
	select {
	case g.audio <- attackSound{c, max(-.85, min(.85, 1.7*(x/g.w-.5)))}:
	default:
	}
}

// Independent of rate-limited extension cues. Keep at most a few milliseconds
// queued at the device so individual shots and impacts can overlap in stereo.
type attackAudio struct {
	events chan attackSound
	done   chan struct{}
}

func startAttackAudio() *attackAudio {
	p := &attackAudio{}
	if bool(C.SDL_InitSubSystem(C.SDL_INIT_AUDIO)) {
		p.events = make(chan attackSound, 16)
		p.done = make(chan struct{})
		go p.run()
	}
	return p
}

func (p *attackAudio) close() {
	if p.done != nil {
		close(p.events)
		<-p.done
		C.SDL_QuitSubSystem(C.SDL_INIT_AUDIO)
	}
}

const attackRate = 48000

func (p *attackAudio) run() {
	defer close(p.done)
	spec := C.SDL_AudioSpec{format: C.SDL_AUDIO_F32, channels: 2, freq: attackRate}
	stream := C.SDL_OpenAudioDeviceStream(C.SDL_AUDIO_DEVICE_DEFAULT_PLAYBACK, &spec, nil, nil)
	if stream == nil {
		return
	}
	defer C.SDL_DestroyAudioStream(stream)
	if !bool(C.SDL_ResumeAudioStreamDevice(stream)) {
		return
	}
	tick := time.NewTicker(4 * time.Millisecond)
	defer tick.Stop()
	var mix attackMix
	var buf [480]float32
	const bytes = C.int(len(buf) * 4)
	for {
		select {
		case e, ok := <-p.events:
			if !ok {
				return
			}
			mix.play(e)
		case <-tick.C:
			queued := C.SDL_GetAudioStreamQueued(stream)
			if queued < 0 {
				return
			}
			for ; queued < bytes*3; queued += bytes {
				mix.read(buf[:])
				if !bool(C.SDL_PutAudioStreamData(stream, unsafe.Pointer(&buf[0]), bytes)) {
					return
				}
			}
		}
	}
}

// One second of interleaved samples. Every envelope ends inside the ring.
type attackMix struct {
	samples [2 * attackRate]float32
	pos     int
}

func (m *attackMix) read(out []float32) {
	for i := range out {
		v := m.samples[m.pos]
		out[i] = .76 * v / (1 + float32(math.Abs(float64(v))))
		m.samples[m.pos] = 0
		m.pos = (m.pos + 1) % len(m.samples)
	}
}

func (m *attackMix) play(e attackSound) {
	// Damped oscillators, falling pitch and filtered noise. Slightly vary
	// the resonances on each hit so a long burst doesn't loop a sample.
	pitch := .91 + .18*rand.Float64()
	layer := func(delay, decay, hz, sweep, noise, volume, pan float64) {
		pos := (m.pos + int(delay*attackRate)*2) % len(m.samples)
		l, r := math.Sqrt(.5-.5*pan), math.Sqrt(.5+.5*pan)
		env := volume
		fade := math.Exp(-1 / (decay * attackRate))
		phase, low := 0., 0.
		step := 2 * math.Pi * pitch / attackRate
		for i := range int(min(1-delay, decay*7) * attackRate) {
			v := 0.
			if hz > 0 {
				phase += step * (hz + sweep)
				sweep *= fade
				v = math.Sin(phase)
			}
			if noise != 0 {
				w := rand.Float64()*2 - 1
				low += (w - low) * math.Abs(noise)
				if noise > 0 {
					v += low
				} else {
					v += w - low
				}
			}
			v *= env * min(1, float64(i)/18)
			m.samples[pos] += float32(v * l)
			m.samples[pos+1] += float32(v * r)
			pos = (pos + 2) % len(m.samples)
			env *= fade
		}
	}
	pan := e.pan
	switch e.cue {
	case cock:
		for i, d := range []float64{0, .11, .15} {
			layer(d, .018, 0, 0, -.23, .32, pan)
			layer(d, .022, 520+float64(i)*390, 120, 0, .12, pan)
			layer(d, .028, 106, -50, 0, .27, pan)
		}
	case shot:
		layer(0, .009, 0, 0, -.2, .96, pan) // crack
		layer(0, .034, 0, 0, .21, 1.8, pan)
		layer(0, .028, 57, 134, 0, .68, pan) // punch
		layer(.006, .069, 0, 0, .045, 1.35, pan)
		layer(.041, .009, 1030, 390, -.25, .13, .43) // bolt
		layer(.084, .061, 0, 0, .23, .22, -.64)      // reflections
		layer(.123, .078, 0, 0, .13, .21, .65)
		layer(.31, .031, 3910, 0, 0, .041, .72) // casing
		layer(.382, .026, 4850, 0, 0, .026, .64)
	case shatter, collapse:
		layer(.009, .026, 0, 0, .64, .48, pan)
		for range 8 {
			d := .012 + .155*rand.Float64()
			layer(d, .009, 0, 0, -.27, .13, pan)
			layer(d, .033, 970+rand.Float64()*5900, 25, 0, .038, pan)
		}
		if e.cue == collapse {
			layer(0, .09, 36, 64, 0, .65, pan)
			layer(.02, .13, 0, 0, .071, 2.1, pan)
			for range 12 {
				layer(.4*rand.Float64(), .035, 0, 0, .3, .38, pan)
			}
		}
	case ricochet:
		layer(.011, .078, 790, 2840, 0, .16, pan)
		layer(.019, .059, 1340, 3130, 0, .095, pan)
	case quack:
		for i, vol := range []float64{.13, .19, .28, .13, .1, .07, .04} {
			h := float64(i + 1)
			layer(0, .098, 118*h, 189*h, .025, vol, pan)
		}
	}
}
