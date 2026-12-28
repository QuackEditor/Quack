import json
import unittest
from unittest.mock import patch

import generate


class CatalogTests(unittest.TestCase):
    def setUp(self):
        self.entry = {
            "id": "test.pond", "version": "1.2.3", "name": "Pond", "api": 3,
            "repository": "https://github.com/test/pond.git", "commit": "f" * 40,
        }
        self.registry = {"format": 1, "extensions": [self.entry]}
        self.base = {"Quack": {"fg": "#FFFFFF", "bg": "#17191f"}}
        self.manifest = self.entry | {"themes": {"night": {
            "name": "Night", "base": "Quack", "colors": {"fg": "#000000"},
        }}}

    def build(self):
        with patch.object(generate, "pinned", return_value=json.dumps(self.manifest)) as read:
            self.read = read
            return generate.catalog(self.registry, self.base, map)

    def test_published_commit_and_inheritance(self):
        data = self.build()
        self.read.assert_called_once_with("test/pond/" + "f" * 40 + "/quack.json")
        built, night = data["themes"]
        self.assertEqual(night["id"], "test.pond/night")
        self.assertEqual(night["colors"], {"fg": "#000000", "bg": "#17191f"})
        self.assertEqual(built["colors"]["fg"], "#FFFFFF")

    def test_delisted(self):
        self.registry["delisted"] = ["test.pond"]
        self.assertEqual(list(self.build()["packs"]), ["built"])
        self.read.assert_not_called()

    def test_no_themes(self):
        del self.manifest["themes"]
        self.assertEqual(len(self.build()["themes"]), 1)

    def test_changed_version(self):
        self.manifest["version"] = "2.0.0"
        with self.assertRaisesRegex(ValueError, "disagree"):
            self.build()

    def test_invalid_override(self):
        self.manifest["themes"]["night"]["colors"]["fg"] = "currentColor"
        with self.assertRaisesRegex(ValueError, "Invalid theme"):
            self.build()
