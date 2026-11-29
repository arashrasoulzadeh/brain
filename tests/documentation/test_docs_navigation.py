import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from docs_navigation import grouped_nav

def flatten(items):
    for entry in items:
        for value in entry.values():
            if isinstance(value, list):
                yield from flatten(value)
            else:
                yield value

class NavigationTest(unittest.TestCase):
    def test_every_document_is_in_navigation_once(self):
        paths = ["index.md", "developers.md", "admins.md", "admin-pages/README.md",
                 "reference/plugins/index.md", "reference/plugins/plugins-auth.md",
                 "implementation/dynamic-runtime.md", "todo.md", "future.md"]
        nav = grouped_nav(reversed(paths))
        self.assertEqual(nav[0], {"Home": "index.md"})
        self.assertCountEqual(list(flatten(nav)), paths)
        self.assertEqual(nav, grouped_nav(paths))
        project = next(item['Project'] for item in nav if 'Project' in item)
        self.assertIn({'TODO': 'todo.md'}, project)
        operate = next(item['Operate'] for item in nav if 'Operate' in item)
        self.assertIn({'Admin pages': [{'Admin page contracts': 'admin-pages/README.md'}]}, operate)

    def test_static_previews_share_brand_and_canonical_paths(self):
        for name in ("index", "developers", "admins", "phase-options"):
            with self.subTest(page=name):
                html = (ROOT / "docs" / (name + ".html")).read_text()
                canonical = "" if name == "index" else name + ".html"
                self.assertIn('href="https://meetarash.ir/brain/' + canonical + '"', html)
                self.assertIn('href="site.css"', html)
                self.assertIn('src="assets/brain.svg"', html)
                self.assertIn('id="main"', html)
        self.assertIn('assets/brand.css', (ROOT / "mkdocs.yml").read_text())
        self.assertIn('assets/brand.css', (ROOT / "docs/site.css").read_text())
