import unittest

from release import candidate


class ReleaseTest(unittest.TestCase):
    def test_failed_builds_do_not_consume_versions(self):
        for changes in (["feat(settings): preview themes", "fix: hover"],
                        ["fix!: change API"], ["refactor: API\n\nBREAKING CHANGE: new API"]):
            self.assertEqual(candidate("v0.9.4", [], changes), "v0.10.0")
        self.assertEqual(candidate("v0.9.4", [], ["perf: faster"]), "v0.9.5")
        self.assertEqual(candidate("v0.9.4", [], ["docs: recipes", "ci: checks"]), "")

    def test_unpublished_tags_only_reserve_numbers(self):
        tags = ["v0.9.4", "v0.10.0", "v0.11.0-dev"]
        self.assertEqual(candidate("v0.9.4", tags, ["feat: missed", "fix: latest"]), "v0.11.0")
        self.assertEqual(candidate("v0.9.4", tags, ["fix: latest"]), "v0.10.1")
