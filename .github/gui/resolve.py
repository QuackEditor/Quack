"""Resolve a manual request. Only reuse packages produced on trusted main."""
import json
import os
import re
import subprocess
import sys

RUNNERS = {
    "linux-amd64": "ubuntu-26.04", "linux-arm64": "ubuntu-26.04-arm",
    "darwin-amd64": "macos-26-intel", "darwin-arm64": "macos-26",
    "windows-amd64": "windows-2025", "windows-arm64": "windows-11-arm",
    "freebsd-amd64": "ubuntu-26.04",
}
GUI = ".github/workflows/interactive-debug.yml"
RELEASE = ".github/workflows/release.yml"


def validate(run, repo, target):
    if (run["head_repository"]["full_name"] != repo or run["head_branch"] != "main"
            or run["status"] != "completed" or run["conclusion"] != "success"):
        raise ValueError("Choose a completed, successful run from this repository's main branch")
    if run["path"] == GUI and run["event"] == "workflow_dispatch":
        return "package-" + target
    if run["path"] == RELEASE and run["event"] == "push" and target.startswith("linux-"):
        return target
    raise ValueError("Choose a GUI test build or a Linux CI build from main")


def resolve(target, mode, run_id, timeout):
    if target not in RUNNERS:
        raise ValueError("Unsupported target. FreeBSD ARM64 runs in the BSD desktop tests.")
    if not timeout.isdecimal() or not 1 <= int(timeout) <= 360:
        raise ValueError("Timeout must be a whole number between 1 and 360 minutes")
    selection = dict(target=target, runner=RUNNERS[target], sha=os.environ["GITHUB_SHA"],
                     minutes=int(timeout))
    if mode == "source":
        if run_id:
            raise ValueError("Clear the prior run ID to build from source")
        if os.getenv("GITHUB_REF_TYPE") == "tag":
            tag = os.environ["GITHUB_REF_NAME"]
            if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
                raise ValueError("Expected a release tag like v0.5.0")
            selection["version"] = tag[1:]
            # Keep the release glibc baseline independent of the GUI test images.
            if target.startswith("linux-"):
                selection["runner"] = "ubuntu-24.04-arm" if target == "linux-arm64" else "ubuntu-24.04"
        return selection
    if mode != "artifact" or not run_id.isascii() or not run_id.isdecimal():
        raise ValueError("Enter the numeric GitHub Actions run ID that built the package")
    repo = os.environ["GITHUB_REPOSITORY"]

    def get(path):
        url = f"repos/{repo}/actions/runs/{run_id}{path}"
        return json.loads(subprocess.check_output(["gh", "api", url]))

    run = get("")
    name = validate(run, repo, target)
    matches = [a for a in get("/artifacts?per_page=100")["artifacts"]
               if a["name"] == name and not a["expired"] and a["digest"]
               and a["workflow_run"]["head_sha"] == run["head_sha"]]
    if len(matches) != 1:
        raise ValueError(f"No unique unexpired {name} package with a digest in that run")
    return dict(selection, artifact=matches[0]["id"], sha=run["head_sha"])


if __name__ == "__main__":
    try:
        os_name, cpu, mode, run_id, timeout = sys.argv[1:]
        system = {"Ubuntu": "linux", "macOS": "darwin", "Windows": "windows", "FreeBSD": "freebsd"}.get(os_name)
        arch = {"x64": "amd64", "ARM64": "arm64"}.get(cpu)
        selection = resolve(f"{system}-{arch}", mode, run_id, timeout)
    except ValueError as exc:
        sys.exit(str(exc))
    with open(os.environ["GITHUB_OUTPUT"], "a") as out:
        for key, value in selection.items():
            print(f"{key}={value}", file=out)
