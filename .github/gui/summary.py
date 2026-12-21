"""Build the Actions summary even when setup, a check or capture failed."""
import json
import os
import platform
from pathlib import Path

env = os.environ
root = Path("evidence")
root.mkdir(exist_ok=True)
native = root / "native/result.json"
internal = root / "internal/result.json"
result = json.loads(native.read_text()) if native.exists() else {}
diag = json.loads(internal.read_text()) if internal.exists() else {}
status = result.get("status", "failed")
if status == "blocked":
    status = "partial" if diag.get("status") == "partial" else "failed"
if env.get("TEST_RESULT") != "success":
    status = "failed"
platform_file = root / "platform.txt"
host = platform_file.read_text().splitlines()[0] if platform_file.exists() else "Not verified"
if env["TARGET"].startswith("freebsd-"):
    host += " (guest VM)"
methods = {
    "Windows": "SendInput and client-area capture",
    "Mac": "CoreGraphics events and window capture",
    "X11": "XTEST and Xvfb screen capture",
    "Internal": "Editor events and OpenGL readback",
}
out = [f"## Quack · {env['TARGET']} · {status.upper()}",
       f"Package commit `{env['PACKAGE_SHA']}` · Test commit `{env['GITHUB_SHA']}`",
       f"Test system · {host}",
       "", "| Check | Result |", "| --- | --- |"]
for file in sorted(Path("dist").glob("*")):
    out.append(f"| Package | `{file.name}` |")
for label, report in [("Native", result), ("Diagnostics", diag)]:
    if not report:
        continue
    line = f"{report['status']} · {methods[report['driver']]} · {len(report['captures'])} screenshots"
    line += " · recording verified" if report["playable"] else " · incomplete recording"
    out.append(f"| {label} | {line} |")
    if report["reason"]:
        out.append(f"| Reason | {report['reason'][:300].replace('|', '/').replace(chr(10), ' ')} |")
if not result:
    out.append("| Native | No complete report. See the failed step and logs. |")
if diag:
    out.append("\nDiagnostics use a separate build of the test commit. Native input and desktop capture remain unverified.")
for method in ("native", "internal"):
    log = root / method / "quack.log"
    if log.exists():
        for line in log.read_text(errors="replace").splitlines():
            if "first frame" in line or "Internal rendering only:" in line:
                renderer = line.split("Quack · ")[-1]
                if any(term in renderer.lower() for term in ("llvmpipe", "softpipe", "software")):
                    renderer += " (software rendering)"
                out.extend(["", "Renderer · " + renderer])
                break
for label in ("package", "evidence"):
    url = env.get(label.upper()+"_URL")
    if label == "package" and env.get("ARTIFACT_ID"):
        url = f"{env['GITHUB_SERVER_URL']}/{env['GITHUB_REPOSITORY']}/actions/runs/{env['BUILD_RUN']}/artifacts/{env['ARTIFACT_ID']}"
    if url:
        out.extend(["", f"[Download {label}]({url})"])
with open(env["GITHUB_STEP_SUMMARY"], "a") as f:
    print("\n".join(out), file=f)
