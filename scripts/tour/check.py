"""Check the encoded streams, frame times and local media kit."""

import json
import subprocess as sp
import sys
import wave
from pathlib import Path

from timeline import END, FPS

if "--encore" in sys.argv:
    from encore import END, shots

movie = Path(sys.argv[1])


def probe(*args):
    return json.loads(sp.check_output(["ffprobe", "-v", "error", *args, "-of", "json", movie]))


video, sound = probe("-show_streams")["streams"]
for stream in (video, sound):
    assert float(stream["start_time"]) == 0 and abs(float(stream["duration"]) - END) < 0.001
assert (
    video["width"],
    video["height"],
    video["avg_frame_rate"],
    video["codec_name"],
    video["pix_fmt"],
) == (1920, 1080, "60/1", "h264", "yuv420p")
assert (sound["sample_rate"], sound["channels"], sound["codec_name"]) == ("48000", 2, "aac")
packets = probe("-select_streams", "v", "-show_packets", "-show_entries", "packet=pts_time")[
    "packets"
]
pts = sorted(float(p["pts_time"]) for p in packets)
assert len(pts) == END * FPS and all(abs(t - i / FPS) < 1e-6 for i, t in enumerate(pts))
if "--encore" in sys.argv:
    # The fresh shell has only "$ " and a cursor. The space after it must
    # stay dark, even for one frame while a second pane is starting up.
    for i, (start, name) in enumerate(shots):
        if name != "localSplit":
            continue
        count = round((shots[i + 1][0] - start) * FPS)
        pixels = sp.check_output(
            [
                "ffmpeg",
                "-v",
                "error",
                "-ss",
                str(start),
                "-i",
                movie,
                "-frames:v",
                str(count),
                "-vf",
                "crop=300:32:1146:802,format=gray",
                "-f",
                "rawvideo",
                "-",
            ]
        )
        assert len(pixels) == count * 300 * 32
        assert max(pixels) < 96, "Unexpected text after the split shell prompt"
with movie.open("rb") as f:
    data = f.read(1024 * 1024)
    assert 0 < data.find(b"moov") < data.find(b"mdat")
for name in ["groove", "harmony", "melody", "foley", "duck", "music", "mix"]:
    with wave.open(f"audio/{name}.wav", "rb") as f:
        assert (f.getframerate(), f.getnchannels(), f.getnframes()) == (48000, 2, 48000 * END)
cues = json.loads(Path("audio/cues.json").read_text())
for cue in cues:
    assert Path("audio/one-shots", cue["clip"] + ".wav").is_file()
    assert 0 <= cue["sample"] < 48000 * END
print(
    f"{movie} · {len(pts)} frames · {FPS} fps · {END} s · {len(cues)} sound cues · {movie.stat().st_size / 1e6:.1f} MB"
)
