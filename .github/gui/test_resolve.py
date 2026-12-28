"""Regression checks for the only boundary where another run supplies code."""
import json
import os
import unittest
from unittest.mock import patch

from resolve import GUI, resolve, validate


class SelectionTest(unittest.TestCase):
    def setUp(self):
        self.repo = "QuackEditor/Quack"
        self.run = dict(path=GUI, head_repository=dict(full_name=self.repo),
                        event="workflow_dispatch", head_branch="main",
                        status="completed", conclusion="success")

    def test_allowed_builds(self):
        self.assertEqual(validate(self.run, self.repo, "windows-arm64"), "package-windows-arm64")
        self.assertEqual(validate(self.run, self.repo, "linux-amd64"), "package-linux-amd64")

    def test_reject_untrusted_runs(self):
        for change in (dict(head_branch="feature"), dict(event="pull_request"),
                       dict(conclusion="failure"), dict(status="in_progress"),
                       dict(path="other.yml"), dict(head_repository=dict(full_name="another/fork"))):
            with self.subTest(change=change), self.assertRaises(ValueError):
                validate(dict(self.run, **change), self.repo, "linux-amd64")

    @patch.dict(os.environ, GITHUB_SHA="current", GITHUB_REPOSITORY="QuackEditor/Quack")
    @patch("resolve.subprocess.check_output")
    def test_artifact_identity(self, fetch):
        run = json.dumps(dict(self.run, head_sha="built"))
        item = dict(name="package-windows-arm64", id=7, expired=False,
                    digest="sha256:example", workflow_run=dict(head_sha="built"))
        args = ("windows-arm64", "artifact", "123", "30")
        fetch.side_effect = [run, json.dumps(dict(artifacts=[item]))]
        selected = resolve(*args)
        self.assertEqual((selected["artifact"], selected["sha"]), (7, "built"))
        for items in ([], [item, item], [dict(item, expired=True)], [dict(item, digest=None)],
                      [dict(item, workflow_run=dict(head_sha="other"))],
                      [dict(item, name="package-windows-amd64")]):
            fetch.side_effect = [run, json.dumps(dict(artifacts=items))]
            with self.subTest(items=items), self.assertRaises(ValueError):
                resolve(*args)

    @patch.dict(os.environ, GITHUB_SHA="current", GITHUB_REF_TYPE="tag", GITHUB_REF_NAME="v0.5.0")
    def test_release(self):
        for target in ("linux-amd64", "linux-arm64", "windows-arm64", "darwin-amd64", "freebsd-amd64"):
            selected = resolve(target, "source", "", "30")
            self.assertEqual(selected["version"], "0.5.0")
            if target.startswith("linux-"):
                self.assertIn("24.04", selected["runner"])
        with patch.dict(os.environ, GITHUB_REF_NAME="v0.5.0-dev"), self.assertRaises(ValueError):
            resolve("linux-amd64", "source", "", "30")

    @patch.dict(os.environ, GITHUB_SHA="current", GITHUB_REF_TYPE="branch")
    @patch.dict(os.environ, RELEASE_CANDIDATE="v0.5.0")
    def test_candidate(self):
        selected = resolve("linux-arm64", "source", "", "30")
        self.assertEqual(selected["version"], "0.5.0")
        self.assertEqual(selected["runner"], "ubuntu-24.04-arm")

    @patch.dict(os.environ, GITHUB_SHA="current", GITHUB_REF_TYPE="branch")
    def test_inputs(self):
        args = ["linux-amd64", "source", "", "30"]
        self.assertEqual(resolve(*args)["runner"], "ubuntu-26.04")
        self.assertEqual(resolve(*args)["minutes"], 30)
        for i, value in [(0, "freebsd-arm64"), (1, "artifact"), (2, "42"), (3, "-1"), (3, "999")]:
            invalid = args.copy()
            invalid[i] = value
            with self.subTest(args=invalid), self.assertRaises(ValueError):
                resolve(*invalid)
