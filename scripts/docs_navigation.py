"""Group every staged document by reader intent, including generated references."""
from pathlib import PurePosixPath

GROUPS = (
    ("Build", ("developers.md", "browser-quickstart.md", "flutter-quickstart.md",
               "clients/", "functions-runtime.md", "playable-arena.md")),
    ("Operate", ("admins.md", "admin-pages/", "runtime-operations.md",
                 "deployment-runbook.md", "restore-runbook.md",
                 "incompatible-migration-recovery.md", "database-scale.md")),
    ("Reference", ("http-api.md", "sdk-reference.md", "plugin-manifest.md",
                   "plugin-guides/", "reference/", "protocol/", "plugins/")),
    ("Architecture", ("plugin-communication.md", "plugin-auth-context.md",
                      "declarative-runtime.md", "unified-execution-architecture.md",
                      "database-redesign.md", "refactoring.md", "plan.md", "implementation/")),
    ("Project", ("repository.md", "quality.md", "roadmap.md", "roadmap_backend.md",
                 "roadmap_admin.md", "roadmap_client.md", "phases.md",
                 "phase-options.md", "CHANGELOG.md", "tests/", "AGENTS.md", "CLAUDE.md", ".agents/")),
)
LABELS = {
    "developers.md": "Developer guide", "admins.md": "Administrator guide",
    "admin-pages/README.md": "Admin page contracts", "plugin-guides/index.md": "Plugin guides",
    "reference/plugins/index.md": "Generated plugin reference",
    "reference/coverage.md": "Documentation inventory", "repository.md": "Repository overview",
    "http-api.md": "HTTP API", "sdk-reference.md": "SDK reference",
    "clients/android/README.md": "Android client", "CHANGELOG.md": "Changelog",
}

def label(path):
    if path in LABELS:
        return LABELS[path]
    item = PurePosixPath(path)
    name = item.parent.name if item.stem.lower() in ("index", "readme") else item.stem
    return name.replace("-", " ").replace("_", " ").capitalize()

SECTION_LABELS = {
    "clients/": "Client libraries", "admin-pages/": "Admin pages",
    "plugin-guides/": "Plugin guides", "reference/": "Generated reference and inventory",
    "protocol/": "Protocol", "plugins/": "Plugin source notes",
    "implementation/": "Implementation notes", "tests/": "Testing",
    ".agents/": "Agent phase guides",
}

def grouped_nav(paths):
    remaining = set(paths)
    nav = []
    if "index.md" in remaining:
        nav.append({"Home": "index.md"})
        remaining.remove("index.md")
    for title, selectors in GROUPS:
        entries = []
        for selector in selectors:
            matched = sorted(p for p in remaining if p.startswith(selector)) if selector.endswith("/") else (
                                 [selector] if selector in remaining else [])
            if not matched:
                continue
            items = [{label(path): path} for path in matched]
            if selector in SECTION_LABELS:
                entries.append({SECTION_LABELS[selector]: items})
            else:
                entries.extend(items)
            remaining.difference_update(matched)
        if entries:
            nav.append({title: entries})
    if remaining:
        nav.append({"Other documentation": [{label(p): p} for p in sorted(remaining)]})
    return nav

def on_files(files, config):
    config.nav = grouped_nav(f.src_uri for f in files.documentation_pages())
    return files
