"""Plan a release without creating a ref or changing a GitHub release."""
import os
import re
import subprocess


def version(tag):
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
        raise ValueError(f"Invalid release tag {tag!r}")
    return tuple(map(int, tag[1:].split(".")))


def candidate(previous, tags, messages):
    # Failed legacy builds left real tags. Reserve their numbers, but never
    # let them cut commits out of the analysis or the release notes.
    major, minor, patch = max([version(previous)] + [
        version(tag) for tag in tags if re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag)
    ])
    fix = False
    for message in messages:
        header = re.match(r"([\w-]+)(?:\([^)]+\))?(!)?: ", message)
        if (header and (header[1] == "feat" or header[2])) or re.search(
                r"^BREAKING[ -]CHANGE: ", message, re.MULTILINE):
            return f"v{major}.{minor + 1}.0"
        if header and header[1] in ("fix", "perf", "revert"):
            fix = True
    return f"v{major}.{minor}.{patch + 1}" if fix else ""


def git(*args):
    return subprocess.check_output(["git", *args], text=True).strip()


if __name__ == "__main__":
    if os.environ["GITHUB_REF_TYPE"] == "tag":
        tag = os.environ["GITHUB_REF_NAME"]
        version(tag)
        previous = ""
    else:
        previous = os.environ["PREVIOUS"]
        version(previous)
        subprocess.run(["git", "merge-base", "--is-ancestor", previous, "HEAD"], check=True)
        messages = git("log", "-z", "--format=%B", f"{previous}..HEAD").split("\0")
        tag = candidate(previous, git("tag", "--list", "v*").splitlines(), messages)
    with open(os.environ["GITHUB_OUTPUT"], "a") as out:
        print(f"previous={previous}", file=out)
        print(f"tag={tag}", file=out)
