package main

/*
#define SDL_MAIN_HANDLED
#include <SDL3/SDL.h>
*/
import "C"

import (
	"math"
	"time"
	"unsafe"
)

const soundRate = 24000

// Each cue is a quiet pair of notes with a short attack and a smooth decay.
func soundSamples(notes [2]int) []float32 {
	const length = soundRate / 5
	const offset = soundRate / 10
	samples := make([]float32, length+offset)
	for i, hz := range notes {
		for j := range length {
			t := float64(j) / soundRate
			decay := 1 - float64(j)/length
			envelope := min(1, t*150) * decay * decay
			samples[i*offset+j] += float32(0.13 * envelope * math.Sin(2*math.Pi*float64(hz)*t))
		}
	}
	return samples
}

type soundPlayer struct {
	next time.Time
	cues chan [2]int
	done chan struct{}
}

// SDL subsystem initialization belongs on the main thread. Device opening
// and playback run off it. Never queue a backlog of extension notifications.
func (w *window) playSound(notes [2]int) {
	if w == nil {
		return
	}
	p := &w.sounds
	now := time.Now()
	if now.Before(p.next) {
		return
	}
	p.next = now.Add(time.Second)
	if p.cues == nil {
		if !bool(C.SDL_InitSubSystem(C.SDL_INIT_AUDIO)) {
			return
		}
		p.cues = make(chan [2]int, 1)
		p.done = make(chan struct{})
		go p.run()
	}
	select {
	case p.cues <- notes:
	default:
	}
}

func (p *soundPlayer) close() {
	if p.cues != nil {
		close(p.cues)
		<-p.done
		C.SDL_QuitSubSystem(C.SDL_INIT_AUDIO)
	}
}

func (p *soundPlayer) run() {
	defer close(p.done)
	spec := C.SDL_AudioSpec{format: C.SDL_AUDIO_F32, channels: 1, freq: soundRate}
	var stream *C.SDL_AudioStream
	var idle <-chan time.Time
	for {
		select {
		case notes, ok := <-p.cues:
			if !ok {
				if stream != nil {
					C.SDL_DestroyAudioStream(stream)
				}
				return
			}
			if stream == nil {
				stream = C.SDL_OpenAudioDeviceStream(C.SDL_AUDIO_DEVICE_DEFAULT_PLAYBACK, &spec, nil, nil)
				if stream == nil {
					continue
				}
			}
			samples := soundSamples(notes)
			if !bool(C.SDL_PutAudioStreamData(stream, unsafe.Pointer(&samples[0]), C.int(len(samples)*4))) || !bool(C.SDL_FlushAudioStream(stream)) || !bool(C.SDL_ResumeAudioStreamDevice(stream)) {
				C.SDL_DestroyAudioStream(stream)
				stream = nil
				idle = nil
				continue
			}
			idle = time.After(2 * time.Second)
		case <-idle:
			C.SDL_DestroyAudioStream(stream)
			stream = nil
			idle = nil
		}
	}
}
