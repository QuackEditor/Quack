"""Lily Hop. All patches, notes, timing and effects are generated here."""

import argparse
import json
import wave
from pathlib import Path

import numpy as np
from scipy.signal import butter, lfilter, sosfilt

import timeline

RATE = 48000
TAU = np.pi * 2
rng = np.random.default_rng(128)
audio = Path("audio")
bank = audio / "one-shots"


def clock(sec):
    return np.arange(round(sec * RATE)) / RATE


def pitch(n):
    return 440 * 2 ** ((n - 69) / 12)


def sine(cycles):
    return np.sin(TAU * cycles)


def env(t, attack, decay):
    return (1 - np.exp(-t / attack)) * np.exp(-t / decay)


def phase(f):
    return np.cumsum(f) / RATE


def noise(t, lo, hi):
    sos = butter(2, [lo, hi], fs=RATE, btype="bandpass", output="sos")
    x = sosfilt(sos, rng.normal(size=len(t)))
    return x / (x.std() + 1e-8)


def write(path, a):
    with wave.open(str(path), "wb") as f:
        f.setnchannels(1 if a.ndim == 1 else 2)
        f.setsampwidth(2)
        f.setframerate(RATE)
        f.writeframes(np.rint(np.clip(a, -1, 1) * 32765).astype("<i2").tobytes())


def hum(note, length, bend=0, open_bill=False):
    # A pulse train, voiced through a rounded, nasal resonator.
    t = clock(length)
    v = t / length
    shape = np.interp(v, [0, 0.15, 0.4, 0.91, 1], [-2, 0.3, 0.04, bend, bend - 1])
    f = pitch(note + (1.6 if open_bill else 1) * shape + 0.18 * sine(5.5 * t))
    q = phase(f)
    vowel = 1220 if open_bill else 790
    x = np.zeros_like(t)
    for k in range(1, 14):
        formant = np.exp(-(((k * f - vowel) / 290) ** 2))
        x += sine(k * q) * (
            0.82 / k**1.8 + formant * 0.52 + 0.17 * np.exp(-(((k * f - 1950) / 340) ** 2))
        )
    x += 0.023 * noise(t, 500, 2600)
    return np.tanh(x) * np.sin(np.pi * v**0.72) ** 0.69


def bubble(hz, length):
    t = clock(length)
    return sine(phase(hz * (0.6 + 1.6 * (1 - np.exp(-t / 0.04))))) * env(t, 0.004, 0.046)


def switch(low, high):
    t = clock(0.11)
    hit = noise(t, 1200, 8500) * env(t, 0.00016, 0.0036)
    body = (sine(low * t) + 0.47 * sine(high * t)) * env(t, 0.00028, 0.012)
    return hit + 0.96 * body + 0.48 * np.roll(hit, 480)


def library():
    clips = {}
    for i, base in enumerate([368, 412, 320, 393, 298, 447]):
        clips[f"key-{i}"] = switch(base, base * 2.36)
    clips["space"] = switch(187, 540)
    clips["mouse-down"] = switch(946, 2790)
    clips["mouse-up"] = switch(1260, 3210)
    for i, f in enumerate([350, 482, 680, 875]):
        clips[f"drop-{i}"] = bubble(f, 0.27)
    for i, (note, dur, end) in enumerate(
        [(65, 0.31, 2), (69, 0.34, -1), (72, 0.41, -3), (65, 0.57, -0.2)]
    ):
        clips[f"hum-{i}"] = hum(note, dur, end)
    clips["quack"] = hum(70, 0.23, -7, True)
    clips["peep"] = hum(74, 0.172, -4, True)
    t = clock(0.78)
    h = noise(t, 150, 690)
    clips["swish"] = (h + 0.16 * noise(t, 1500, 3900)) * np.sin(np.pi * t / 0.78) ** 3
    t = clock(0.56)
    clips["splash"] = noise(t, 1180, 5820) * env(t, 0.011, 0.094)
    for _ in range(24):
        i = int(rng.uniform(0.012, 0.29) * RATE)
        b = bubble(rng.uniform(520, 1750), 0.21)
        clips["splash"][i : i + len(b)] += b * rng.uniform(0.37, 0.95)
    t = clock(1.35)
    clips["chime"] = sum(sine(pitch(n) * t) * env(t, 0.002, 0.21) for n in (77, 84, 88))
    for name, x in clips.items():
        x[-320:] *= np.linspace(1, 0, 320)
        x *= 0.94 / np.max(np.abs(x))
        write(bank / f"{name}.wav", x)
    return clips


def patch(voice, n, dur):
    f = pitch(n)
    t = clock(dur + (0.85 if voice in ["bell", "keys"] else 0.16))
    q = f * t
    gate = np.exp(-np.maximum(t - dur, 0) / {"bell": 0.25, "keys": 0.17}.get(voice, 0.037))
    if voice == "keys":
        x = (
            sine(q + 0.15 * sine(2 * q) * np.exp(-7 * t))
            + 0.24 * sine(1.002 * q)
            + 0.09 * sine(3.005 * q)
        )
        x *= env(t, 0.007, 1.08)
    if voice == "bell":
        x = (
            sine(q)
            + 0.32 * sine(q * 2.013) * np.exp(-5 * t)
            + 0.21 * sine(4.01 * q) * np.exp(-9 * t)
        )
        x *= env(t, 0.0022, 0.39)
    if voice == "pluck":
        x = sine(q + 0.28 * np.exp(-15 * t) * sine(2 * q)) + 0.33 * sine(q * 2.004)
        x *= env(t, 0.002, 0.114)
    if voice == "bass":
        q = phase(f * (1 + 0.07 * np.exp(-t * 48)))
        x = sine(q) + 0.44 * sine(2 * q) * np.exp(-2 * t) + 0.19 * sine(3 * q) * np.exp(-6 * t)
        x = np.tanh(1.4 * x) * env(t, 0.002, 0.54)
    if voice == "reed":
        q = phase(f * (1 - 0.07 * np.exp(-t * 48) + 0.004 * sine(5 * t)))
        x = (sine(q) + 0.29 * sine(2 * q) + 0.2 * sine(3 * q)) * env(t, 0.014, 0.61)
    return x * gate


def drums():
    t = clock(0.42)
    kick = sine(phase(51 + 151 * np.exp(-t / 0.028))) * env(t, 0.0013, 0.087)
    kick += 0.14 * noise(t, 1000, 4600) * env(t, 0.0001, 0.004)
    snare = 0.56 * noise(t, 1200, 9000) * env(t, 0.0016, 0.058)
    snare += sine(192 * t) * env(t, 0.0007, 0.048)
    clap = noise(t, 860, 4500) * sum(
        env(np.maximum(t - d, 0), 0.0004, 0.024) for d in [0, 0.013, 0.024]
    )
    rim = (sine(t * 441) + 0.68 * sine(1227 * t) + 0.5 * noise(t, 2500, 7300)) * env(
        t, 0.0002, 0.019
    )
    hat = noise(t, 6400, 14700)
    shaker = noise(t, 3800, 12400) * env(t, 0.013, 0.032)
    return {
        "kick": kick,
        "snare": snare,
        "clap": clap,
        "rim": rim,
        "hat": hat * env(t, 0.001, 0.025),
        "open": hat * env(t, 0.002, 0.089),
        "shaker": shaker,
    }


# F major. Bass root followed by a close right-hand voicing.
chords = {
    "F": (41, 57, 60, 64, 67),
    "Dm": (38, 53, 57, 60, 64),
    "Gm": (43, 58, 62, 65, 69),
    "C": (36, 52, 58, 62, 69),
    "Am": (45, 55, 60, 64, 71),
    "D": (38, 54, 60, 64, 69),
    "Bb": (34, 53, 57, 60, 62),
    "Bbm": (34, 53, 56, 60, 62),
    "A": (33, 55, 58, 61, 64),
    "Eb": (39, 55, 61, 65, 69),
    "F6": (41, 53, 57, 60, 62, 67),
}
sections = {
    "count": "F C",
    "pond": "F Dm Gm C Am D Gm C",
    "swim": "Bb Am Gm F Bb Am Gm C",
    "dusk": "Dm A Dm A Gm Am Bb Bbm",
    "dawn": "F Am Bb C",
    "solo": "Am D Gm C Am D Gm C",
    "hop": "F Dm Bb C Am D Gm C",
    "lift": "Bb Am Gm C F D Eb C",
    "out": "Bb Bbm Gm C F6 F6",
}
form = ["count", "pond", "swim", "dusk", "dawn", "solo", "hop", "lift", "out"]


def arrangement(parts, bpm, seconds=None):
    progression = [(part, i, key) for part in parts for i, key in enumerate(sections[part].split())]
    if seconds is None:
        return progression, bpm
    # Fit whole bars, always resolving to the last F6. Reprise the middle
    # sections for longer edits without repeating the count-in or ending.
    bars = max(2, round(seconds * bpm / 240))
    ending = progression[-min(6, max(2, bars // 3)) :]
    body = progression[:-6]
    while len(body) + len(ending) < bars:
        body.extend(progression[2:-6])
    return body[: bars - len(ending)] + ending, 240 * bars / seconds


def arrange(parts, bpm, seconds=None, picture=timeline):
    if picture is not timeline and parts == form and seconds is None:
        parts_for_music = [*parts[:-3], "swim", *parts[-3:]]
    else:
        parts_for_music = parts
    progression, bpm = arrangement(parts_for_music, bpm, seconds)
    beat = 60 / bpm
    duration = round(len(progression) * 4 * beat * RATE)

    def stereo():
        return np.zeros((duration, 2), dtype=np.float32)

    tracks = {part: stereo() for part in ["groove", "harmony", "melody", "foley", "duck"]}
    clips = library()
    kit = drums()
    for name, x in kit.items():
        write(bank / f"{name}.wav", x * 0.9 / np.max(np.abs(x)))
    log = []

    def add(part, at, x, gain, pan=0):
        i = round(at * RATE)
        length = min(len(x), duration - i)
        if i < 0 or length <= 0:
            return
        dst = tracks[part][i : i + length]
        for j, s in enumerate((-1, 1)):
            dst[:, j] += x[:length] * (gain * np.sqrt(1 + pan * s))

    for bar, (part, i, key) in enumerate(progression):
        start = bar * 4 * beat
        root, *chord = chords[key]

        def pos(step, start=start):
            return start + (step + 0.115 * (step % 2 == 1)) * beat / 4

        def note(voice, step, n, beats, gain, pan=0):
            track = {"bass": "groove", "reed": "melody", "bell": "melody"}.get(voice, "harmony")
            add(track, pos(step), patch(voice, n, beats * beat), gain, pan)

        sparse = part == "count" or part == "dusk" and i in (2, 3, 6, 7)
        last = part == "out" and i >= 4
        if last and i == 5:
            continue
        # A gentle strum, two offbeat answers and a short muted guitar sound.
        for j, n in enumerate(chord):
            pan = (j - 1.6) * 0.23
            note("keys", 0.054 * j, n, 5 if last else (2.76 if sparse else 1.24), 0.081, pan)
            if not last and not sparse:
                for step in (6, 11 if bar % 2 == 0 else 13):
                    note("keys", step + 0.05 * j, n, 0.46, 0.057, pan)
                if i % 4 in [0, 2]:
                    note("pluck", 9, n + 12, 0.31, 0.033, -0.31)
                    note("pluck", 14, n + 12, 0.38, 0.032, 0.42)
        note("bass", 0, root, 4 if last else (2.7 if sparse else 0.8), 0.259)
        if last:
            for j, n in enumerate([65, 69, 72, 76, 79, 81, 84]):
                note("bell", j, n, 0.9, 0.085, (j - 3) * 0.2)
            continue
        if not sparse:
            nxt = chords[progression[(bar + 1) % len(progression)][2]][0]
            line = [
                (3, 12, 0.31),
                (6, 7, 0.59),
                (9, 0, 0.7),
                (12, 12, 0.47),
                (15, nxt - root - 1, 0.19),
            ]
            if bar % 2:
                line = [
                    (4, 7, 0.42),
                    (6, 10 if key in ["C", "Gm", "Dm", "Am", "D"] else 12, 0.39),
                    (8, 12, 0.62),
                    (11, 7, 0.42),
                    (14, nxt - root + 1, 0.32),
                ]
            for step, p, d in line:
                note("bass", step, root + p, d, 0.194)
        # Backbeat, swung hats, ghost notes and turnaround fills.
        if part != "count":
            for j in [0, 10] if sparse else ([0, 6, 10, 14] if i % 2 else [0, 7, 10]):
                add("groove", pos(j), kit["kick"], 0.35 if not j else 0.28)
            for j in [4, 12]:
                add("groove", pos(j) + 0.008, kit["rim"], 0.154, -0.1)
                if not sparse:
                    add("groove", pos(j) + 0.014, kit["snare"], 0.139, 0.05)
                    add("groove", pos(j) + 0.008, kit["clap"], 0.064, 0.22)
            for j in range(0, 16, 2):
                voice = "open" if j == 14 and bar % 2 else "hat"
                add("groove", pos(j), kit[voice], 0.039 if j % 4 else 0.024, 0.29)
                if not sparse:
                    add("groove", pos(j + 1), kit["shaker"], rng.uniform(0.018, 0.035), -0.47)
            if i % 4 == 3:
                for j in [11, 14, 15]:
                    add("groove", pos(j), kit["rim"], 0.071, 0.35)

        # A question and its answer. The same tune comes back on a different
        # instrument after the merge. Leave space for the clicks and the duck.
        motifs = [
            [(0, 69, 1), (5, 72, 0.5), (8, 76, 0.47), (10, 74, 0.35), (12, 72, 0.72)],
            [(2, 69, 0.65), (5, 65, 0.4), (8, 64, 0.55), (11, 65, 1)],
            [(0, 67, 0.37), (3, 70, 0.7), (7, 74, 0.58), (10, 77, 0.53), (13, 81, 0.48)],
            [(0, 79, 0.65), (4, 76, 0.54), (7, 74, 0.66), (11, 72, 0.84)],
            [(3, 72, 0.71), (7, 76, 0.42), (9, 79, 0.42), (12, 81, 0.7)],
            [(1, 81, 0.53), (4, 78, 0.56), (7, 76, 0.37), (10, 74, 0.96)],
            [(0, 70, 0.9), (6, 69, 0.52), (9, 67, 0.39), (12, 65, 0.68)],
            [(1, 64, 0.42), (4, 67, 0.6), (8, 70, 0.46), (11, 67, 0.66)],
        ]
        if picture is not timeline:
            # Encore hook: two pickups, then an ascending answer.
            motifs[0] = [(0, 72, 0.43), (3, 69, 0.31), (6, 72, 0.55), (9, 77, 0.61), (12, 81, 0.66)]
            motifs[1] = [
                (0, 81, 0.41),
                (3, 77, 0.55),
                (6, 74, 0.44),
                (10, 72, 0.25),
                (12, 69, 0.69),
            ]
            motifs[3] = [(0, 79, 0.32), (3, 76, 0.43), (6, 72, 0.6), (9, 74, 0.44), (12, 76, 0.67)]
        if part in ["pond", "hop", "solo"]:
            motif = motifs[(i + 4) % 8 if part == "solo" else i]
            if part == "solo" and i % 2 == 0:
                motif = motif[:2]
        elif part == "count":
            motif = motifs[0 if not i else 3]
        else:
            pattern = [0, 2, 1, 3] if i % 2 else [2, 1, 0, 1]
            motif = [(step, chord[j] + 12, 0.62) for j, step in zip(pattern, [2, 5, 8, 12])]
            if sparse or i % 3 == 1:
                motif = motif[::2]
        voice = "reed" if (part in ["solo", "hop", "dawn"] and i % 4 < 2) else "bell"
        for step, n, length in motif:
            level = 0.076 if voice == "reed" else 0.101
            note(voice, step, n, length, level, 0.10 * np.sin(i * 1.37))
            if part in ["lift", "dawn", "count"] and step <= 7:
                note("pluck", step, n - 12, 0.31, 0.06, -0.31)

    def trigger(name, t, level, pan=0):
        log.append(
            {
                "sample": round(t * RATE),
                "seconds": round(t, 5),
                "clip": name,
                "gain": level,
                "pan": round(pan, 4),
            }
        )
        add(
            "duck" if name.startswith(("hum", "quack", "peep")) else "foley",
            t,
            clips[name],
            level,
            pan,
        )

    # Voice and interaction cues stay at their frame times for the picture mix.
    # A custom form renders as an independent music bed.
    if seconds is None and parts == form and bpm == 120:
        for t, x, y, style in picture.clicks:
            if style == "hover":
                continue
            pan = (x / 768 - 1) * 0.52
            for dt in [0, 0.095] if style == "double" else [0]:
                trigger("mouse-down", t + dt, 0.218, pan)
                if style != "press":
                    trigger("mouse-up", t + dt + 0.057, 0.154, pan)
        for t, char in picture.keys:
            name = "space" if char == " " or char == "Esc" else f"key-{rng.integers(6)}"
            trigger(name, t, 0.238, rng.uniform(-0.24, 0.24))
        for t, end, name, _, x, y, u, v in picture.drags:
            trigger("mouse-up", end, 0.183, (u / 768 - 1) * 0.49)
            trigger("swish", t + 0.036, 0.076)
            if name in ["twin", "glide"]:
                for i in range(7):
                    trigger("drop-" + str(i % 4), t + 0.48 + 0.471 * i, 0.046, 0.53)
        if picture is timeline:
            lily_cues(trigger)
        else:
            picture.accents(trigger)
    (audio / "cues.json").write_text(json.dumps(sorted(log, key=lambda x: x["sample"]), indent=2))
    mix = stereo()
    music = stereo()
    for part, bus in tracks.items():
        # Two short stereo reflections and a quiet, filtered eighth-note echo.
        wet = 0.05 if part in ["groove", "foley"] else 0.153
        for ear in range(2):
            for delay, level in [
                (0.037 + 0.014 * ear, 0.52),
                (0.068 - 0.009 * ear, 0.38),
                (beat * (0.75 if ear else 0.5), 0.85),
                (beat * 1.5, 0.39),
            ]:
                d = round(delay * RATE)
                bus[d:, ear] += level * wet * lfilter([0.34], [1, -0.66], bus[:-d, 1 - ear])
        bus[-round(0.76 * RATE) :] *= np.linspace(1, 0, round(0.76 * RATE))[:, None]
        mix += bus
        if part not in ("duck", "foley"):
            music += bus
        write(audio / (part + ".wav"), bus)
    write(audio / "music.wav", np.tanh(1.46 * music) * 0.89)
    write(audio / "mix.wav", np.tanh(1.57 * mix) * 0.92)
    print(f"{len(progression)} bars at {bpm} BPM, {duration / RATE:g} seconds, {len(log)} effects")


def lily_cues(trigger):
    for t in (
        3.4,
        14.4,
        22,
        28.04,
        35.42,
        42.47,
        50.09,
        56.95,
        66.43,
        70.07,
        77.92,
        81.07,
        83.09,
        85.09,
        87.09,
        90.23,
        95.02,
        103.62,
        113.38,
    ):
        trigger("swish", t, 0.076)
    for i, t in enumerate(
        [
            0.17,
            0.41,
            1.22,
            1.36,
            1.49,
            1.64,
            4,
            5.08,
            6.34,
            7,
            9.65,
            11.5,
            13.5,
            21.3,
            25.32,
            31,
            37.78,
            40.86,
            43,
            46.43,
            49.98,
            53,
            55.18,
            58.77,
            60.57,
            65.12,
            68,
            72,
            75.62,
            80.14,
            83.47,
            85.47,
            87.47,
            90.5,
            94.14,
            96,
            98.8,
            100.51,
            106.45,
            108.36,
            111.46,
            114.72,
            115,
            115.2,
        ]
    ):
        trigger("drop-" + str(i % 4), t, 0.134 if i < 6 else 0.087, 0.34 * np.sin(i * 2))
    for t in [0.76, 1.42, 114.66]:
        trigger("splash", t, 0.176)
    for t in [51.83, 75.74, 101.82, 116]:
        trigger("chime", t, 0.164)
    for t, phrase in [
        (0.02, "01"),
        (2.24, "pq"),
        (9.92, "10"),
        (12.74, "2"),
        (19.9, "q"),
        (34.85, "01"),
        (40.98, "q"),
        (46.66, "12"),
        (52.1, "012"),
        (56.24, "p"),
        (60.87, "11"),
        (64.93, "q"),
        (72.02, "1"),
        (75.84, "03"),
        (88.24, "pq"),
        (94.45, "1"),
        (102.04, "11"),
        (108.8, "02"),
        (114.1, "01"),
        (115.36, "p"),
        (117.07, "120"),
        (118.64, "pq"),
    ]:
        for i, ch in enumerate(phrase):
            name = {"q": "quack", "p": "peep"}.get(ch, "hum-" + ch)
            trigger(name, t + i * 0.361, 0.188 if ch.isdigit() else 0.169, -0.18 + 0.19 * i)


if __name__ == "__main__":
    args = argparse.ArgumentParser()
    args.add_argument("--encore", action="store_true", help="use the Encore edit and hook")
    length = args.add_mutually_exclusive_group()
    length.add_argument(
        "--seconds", type=float, help="fit music to this duration, preserving the ending"
    )
    length.add_argument("--form", nargs="+", choices=list(sections), default=form)
    args.add_argument("--bpm", type=float, default=120)
    args.add_argument("--output", type=Path, default=audio)
    opts = args.parse_args()
    if not 60 <= opts.bpm <= 200:
        args.error("choose a tempo between 60 and 200 BPM")
    if opts.seconds is not None and opts.seconds < 4:
        args.error("allow at least four seconds for a cadence")
    if opts.output == audio and (opts.form != form or opts.seconds or opts.bpm != 120):
        args.error("use --output to keep a new arrangement separate from the picture mix")
    audio = opts.output
    bank = audio / "one-shots"
    bank.mkdir(parents=True, exist_ok=True)
    picture = timeline
    if opts.encore:
        import encore as picture
    arrange(opts.form, opts.bpm, opts.seconds, picture)
