"""Run the actual Brain executable; GOCOVERDIR is inherited in coverage CI."""
import json
import os
import signal
import socket
import sqlite3
import time
from urllib.error import HTTPError
from urllib.request import urlopen
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]


class CLITest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(cls.temp.cleanup)
        cls.binary = Path(os.environ.get("BRAIN_TEST_CLI", Path(cls.temp.name) / "brain")).resolve()
        if "BRAIN_TEST_CLI" not in os.environ:
            subprocess.run(["go", "build", "-o", str(cls.binary), "./cmd/brain"], cwd=ROOT, check=True)

    def cli(self, *args, expected=0, contains="", **env):
        environment = os.environ.copy()
        for key in ("HTTP_ADDRESS", "OPERATOR_USERNAME", "OPERATOR_SECRET", "PROJECTS_FILE", "RUNTIME_DSN", "MIGRATION_DSN"):
            environment.pop(key, None)
        environment.update(env)
        result = subprocess.run([str(self.binary), *map(str, args)], cwd=ROOT, env=environment,
                                capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
        self.assertIn(contains, result.stdout + result.stderr)
        return result.stdout

    def test_health_only_serves_and_shuts_down(self):
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        env = os.environ.copy()
        env.update(HTTP_ADDRESS=f"127.0.0.1:{port}", RUNTIME_DSN="", MIGRATION_DSN="")
        process = subprocess.Popen([str(self.binary), "health-only"], cwd=ROOT, env=env,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            for _ in range(100):
                if process.poll() is not None:
                    self.fail(f"health server exited: {process.communicate()}")
                try:
                    with urlopen(f"http://127.0.0.1:{port}/_system/livez", timeout=1) as response:
                        self.assertEqual(response.status, 200)
                    break
                except OSError:
                    time.sleep(0.05)
            else:
                self.fail("health server never became live")
            with self.assertRaises(HTTPError) as error:
                urlopen(f"http://127.0.0.1:{port}/_system/readyz", timeout=1)
            self.assertEqual(error.exception.code, 503)
            process.send_signal(signal.SIGTERM)
            stdout, stderr = process.communicate(timeout=10)
            self.assertEqual(process.returncode, 0, stdout + stderr)
        finally:
            if process.poll() is None:
                process.kill()
                process.communicate()

    def test_health_only_reports_listen_failure(self):
        self.cli("health-only", expected=1, contains="missing port in address",
                 HTTP_ADDRESS="invalid-address")

    def test_every_plugin_contract_in_both_formats(self):
        for manifest in sorted(ROOT.glob("plugins/*/plugin.yaml")) + sorted(ROOT.glob("examples/*/plugin.yaml")):
            with self.subTest(manifest=manifest):
                self.assertTrue(self.cli("plugin-contract", manifest, "markdown").strip())
                self.assertTrue(self.cli("plugin-contract", manifest, "typescript").strip())

    def test_invalid_contract_requests(self):
        self.cli("plugin-contract", expected=1, contains="usage:")
        self.cli("plugin-contract", ROOT / "absent.yaml", "markdown", expected=1)
        self.cli("plugin-contract", ROOT / "plugins/arena/plugin.yaml", "unknown", expected=1, contains="unknown contract format")

    def test_bootstrap_commands(self):
        self.cli("bootstrap-dashboard", contains="dashboard plugin")
        self.cli("bootstrap-operator", OPERATOR_USERNAME="fixture", OPERATOR_SECRET="fixture-secret", contains="bootstrapped")
        self.cli("bootstrap-operator", expected=1)

    def test_object_manifest(self):
        path = Path(self.temp.name) / "objects.json"
        path.write_text('{"objects":[{"project_id":"p","object_key":"file","version_id":"v1"}]}', encoding="utf-8")
        self.cli("verify-object-manifest", path, contains="object manifest verified")
        path.write_text("invalid", encoding="utf-8")
        self.cli("verify-object-manifest", path, expected=1, contains="invalid object version manifest")

    def test_production_configuration_rejects_unsafe_startup(self):
        self.cli(expected=1, contains="HTTP_ADDRESS is required")
        self.cli(expected=1, contains="OPERATOR_USERNAME and OPERATOR_SECRET are required", HTTP_ADDRESS="127.0.0.1:0")
        env = dict(HTTP_ADDRESS="127.0.0.1:0", OPERATOR_USERNAME="fixture", OPERATOR_SECRET="fixture-secret")
        self.cli(expected=1, contains="PostgreSQL application storage is not wired", RUNTIME_DSN="fixture", **env)
        for value in ("", ":memory:", "file:fixture"):
            self.cli(expected=1, contains="PROJECTS_FILE must name an explicit durable SQLite file", PROJECTS_FILE=value, **env)

    def test_database_schema_plan(self):
        with tempfile.TemporaryDirectory() as directory:
            definition = Path(directory) / "table.json"
            definition.write_text('{"name":"widgets","columns":[{"name":"title","type":"string"}]}', encoding="utf-8")
            output = self.cli("database-schema-plan", "alpha", definition)
            for statement in ('CREATE TABLE ', '"widgets"', '"title" TEXT NOT NULL',
                              'ENABLE ROW LEVEL SECURITY', 'FORCE ROW LEVEL SECURITY',
                              'REVOKE ALL ON', '_brain_capture'):
                self.assertIn(statement, output)
            self.cli("database-schema-plan", "invalid/project", definition,
                     expected=1, contains="invalid project ID")
            self.cli("database-schema-plan", "alpha", expected=1, contains="table definition file required")
            self.cli("database-schema-plan", "alpha", Path(directory) / "missing.json",
                     expected=1, contains="table definition unavailable")
            for invalid in ("{", '{"name":"widgets","unexpected":true}', '{"name":"widgets"} {}',
                            " " * (128 * 1024 + 1)):
                with self.subTest(invalid=invalid[:80]):
                    definition.write_text(invalid, encoding="utf-8")
                    self.cli("database-schema-plan", "alpha", definition,
                             expected=1, contains="invalid table definition")
            definition.write_text('{"name":"_brain_private","columns":[]}', encoding="utf-8")
            self.cli("database-schema-plan", "alpha", definition, expected=1, contains="invalid database query")

    def test_database_commands_require_existing_active_project(self):
        self.cli("database-unknown", "alpha", expected=1, contains="usage:")
        self.cli("database-provision", "alpha", "extra", expected=1, contains="usage: brain database-provision PROJECT")
        self.cli("database-migration-review", "alpha", "widgets", expected=1, contains="offline migration required",
                 BRAIN_DATABASE_MIGRATION_OFFLINE="0")
        self.cli("database-migration-review", "bad/project", "widgets", expected=1, contains="invalid project ID",
                 BRAIN_DATABASE_MIGRATION_OFFLINE="1")
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "projects.sqlite"
            offline = dict(BRAIN_DATABASE_MIGRATION_OFFLINE="1", BRAIN_DATABASE_MIGRATION_DSN="")
            for args in (("database-provision", "alpha"), ("database-migration-review", "alpha", "widgets")):
                for value in ("", ":memory:", "file:fixture", str(path), directory):
                    self.cli(*args, expected=1, contains="existing PROJECTS_FILE required",
                             PROJECTS_FILE=value, **offline)
            self.assertFalse(path.exists())
            path.write_bytes(b"not a SQLite database")
            for args in (("database-provision", "alpha"), ("database-migration-review", "alpha", "widgets")):
                self.cli(*args, expected=1, contains="project store unavailable",
                         PROJECTS_FILE=str(path), **offline)
            path.unlink()
            with sqlite3.connect(path) as connection:
                connection.execute("CREATE TABLE projects (id TEXT PRIMARY KEY, active INTEGER NOT NULL)")
                connection.executemany("INSERT INTO projects VALUES (?, ?)", [("alpha", 1), ("disabled", 0)])
            for command in ("database-provision", "database-migration-review"):
                for project in ("missing", "disabled", "alpha"):
                    args = (command, project) if command == "database-provision" else (command, project, "widgets")
                    self.cli(*args, expected=1,
                             contains="relational storage unavailable" if project == "alpha" else "active project required",
                             PROJECTS_FILE=str(path), **offline)

    def test_credential_receipt_maintenance_requires_offline_confirmation(self):
        command = "database-migration-reclaim-credential-receipts"
        self.cli(command, "alpha", "100", "--confirm", expected=1,
                 contains="offline migration required", BRAIN_DATABASE_MIGRATION_OFFLINE="0")
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "projects.sqlite"
            with sqlite3.connect(path) as connection:
                connection.execute("CREATE TABLE projects (id TEXT PRIMARY KEY, active INTEGER NOT NULL)")
                connection.executemany("INSERT INTO projects VALUES (?, ?)", [("alpha", 1), ("disabled", 0)])
            env = dict(PROJECTS_FILE=str(path), BRAIN_DATABASE_MIGRATION_OFFLINE="1",
                       BRAIN_DATABASE_MIGRATION_DSN="")
            self.cli(command, "alpha", "100", expected=1, contains="usage:", **env)
            for limit in ("0", "1001", "invalid"):
                self.cli(command, "alpha", limit, "--confirm", expected=1,
                         contains="receipt reclaim limit", **env)
            self.cli(command, "disabled", "100", "--confirm", expected=1,
                     contains="active project required", **env)
            self.cli(command, "alpha", "100", "--confirm", expected=1,
                     contains="relational storage unavailable", **env)

    def test_credential_secret_commands_validate_before_mutation(self):
        issue = "database-migration-credential-issue"
        rotate = "database-migration-credential-rotate"
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "projects.sqlite"
            with sqlite3.connect(path) as connection:
                connection.execute("CREATE TABLE projects (id TEXT PRIMARY KEY, active INTEGER NOT NULL)")
                connection.executemany("INSERT INTO projects VALUES (?, ?)", [("alpha", 1), ("disabled", 0)])
            scope = Path(directory) / "scope.json"
            output = Path(directory) / "bearer"
            scope.write_text('[{"database":"database","table":"items","operation":"read","read_columns":["id"]}]',
                             encoding="utf-8")
            env = dict(PROJECTS_FILE=str(path), BRAIN_DATABASE_MIGRATION_OFFLINE="1",
                       BRAIN_DATABASE_DSN="", BRAIN_DATABASE_MIGRATION_DSN="")
            self.cli(issue, "alpha", scope, "3600", output, expected=1, contains="usage:", **env)
            self.cli(issue, "alpha", scope, "0", output, "--confirm", expected=1,
                     contains="credential lifetime", **env)
            self.cli(issue, "disabled", scope, "3600", output, "--confirm", expected=1,
                     contains="active project required", **env)
            self.cli(issue, "alpha", scope, "3600", output, "--confirm", expected=1,
                     contains="relational storage unavailable", **env)
            self.assertFalse(output.exists())
            output.write_text("existing", encoding="utf-8")
            self.cli(issue, "alpha", scope, "3600", output, "--confirm", expected=1,
                     contains="output must not already exist", **env)
            self.assertEqual(output.read_text(encoding="utf-8"), "existing")
            output.unlink()
            self.cli(rotate, "alpha", "a" * 32, "0", "3600", output, "--confirm",
                     expected=1, contains="invalid credential generation", **env)
            self.cli(rotate, "alpha", "a" * 32, "1", "3600", output, "--confirm",
                     expected=1, contains="relational storage unavailable", **env)
            scope.write_text('[{"database":"database","table":"items","table":"other","operation":"read"}]',
                             encoding="utf-8")
            self.cli(issue, "alpha", scope, "3600", output, "--confirm", expected=1,
                     contains="invalid credential scope", **env)
            self.assertFalse(output.exists())

    def test_host_credential_execution_rejects_untrusted_inputs(self):
        command = "database-credential-execute"
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "projects.sqlite"
            with sqlite3.connect(path) as connection:
                connection.execute("CREATE TABLE projects (id TEXT PRIMARY KEY, active INTEGER NOT NULL)")
                connection.executemany("INSERT INTO projects VALUES (?, ?)", [("alpha", 1), ("disabled", 0)])
            bearer = Path(directory) / "bearer"
            bearer.write_text("a" * 32 + "." + "b" * 64 + "\n", encoding="utf-8")
            bearer.chmod(0o600)
            request = Path(directory) / "request.json"
            request.write_text('{"table":"items","columns":["name"]}', encoding="utf-8")
            env = dict(PROJECTS_FILE=str(path), BRAIN_DATABASE_HOST_COMMAND="1", BRAIN_DATABASE_DSN="")
            self.cli(command, "alpha", "records.list", bearer, request, expected=1,
                     contains="trusted host execution required", BRAIN_DATABASE_HOST_COMMAND="0")
            self.cli(command, "alpha", "records.upsert", bearer, request, expected=1,
                     contains="unsupported credential operation", **env)
            bearer.chmod(0o644)
            self.cli(command, "alpha", "records.list", bearer, request, expected=1,
                     contains="private bearer file required", **env)
            bearer.chmod(0o600)
            link = Path(directory) / "linked-bearer"
            link.symlink_to(bearer)
            self.cli(command, "alpha", "records.list", link, request, expected=1,
                     contains="private bearer file required", **env)
            request.write_text('{"table":"items","project_id":"alpha"}', encoding="utf-8")
            self.cli(command, "alpha", "records.list", bearer, request, expected=1,
                     contains="invalid credential request identity", **env)
            request.write_text('{"table":"items","columns":["name"]}', encoding="utf-8")
            self.cli(command, "disabled", "records.list", bearer, request, expected=1,
                     contains="active project required", **env)
            self.cli(command, "alpha", "records.list", bearer, request, expected=1,
                     contains="relational storage unavailable", **env)
            self.cli(command, "alpha", "records.list", bearer, request, expected=1,
                     contains="invalid host database policy authority",
                     **dict(env, BRAIN_DATABASE_POLICY_AUTHORITY="unknown"))
            self.cli(command, "alpha", "records.list", bearer, request, expected=1,
                     contains="relational storage unavailable",
                     **dict(env, PROJECTS_FILE="", BRAIN_DATABASE_POLICY_AUTHORITY="postgres"))

    def test_database_migration_validates_before_connecting(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "projects.sqlite"
            with sqlite3.connect(path) as connection:
                connection.execute("CREATE TABLE projects (id TEXT PRIMARY KEY, active INTEGER NOT NULL)")
                connection.execute("INSERT INTO projects VALUES ('alpha', 1)")
            env = dict(PROJECTS_FILE=str(path), BRAIN_DATABASE_MIGRATION_OFFLINE="1",
                       BRAIN_DATABASE_MIGRATION_DSN="")
            for args, message in (
                (("database-migration-review",), "database migration project required"),
                (("database-migration-review", "alpha"), "usage: brain database-migration-review"),
                (("database-migration-review", "alpha", "widgets", "extra"), "usage: brain database-migration-review"),
                (("database-migration-register", "alpha", "widgets"), "usage: brain database-migration-register"),
                (("database-migration-unknown", "alpha", "widgets"), "unknown database migration command"),
                (("database-migration-policy-seed", "alpha"), "usage: brain database-migration-policy-seed"),
                (("database-migration-policy-seed", "alpha", "--confirm"), "legacy policy missing"),
                (("database-migration-policy-audit", "alpha"), "usage: brain database-migration-policy-audit"),
                (("database-migration-policy-audit", "alpha", "-1", "10"), "invalid policy audit cursor"),
                (("database-migration-policy-audit", "alpha", "0", "101"), "invalid policy audit limit"),
                (("database-migration-policy-audit", "alpha", "0", "10"), "relational storage unavailable"),
                (("database-migration-model-seed", "alpha"), "usage: brain database-migration-model-seed"),
                (("database-migration-session-seed", "alpha"), "usage: brain database-migration-session-seed"),
                (("database-migration-session-audit", "alpha", "-1", "10"), "invalid session audit cursor"),
                (("database-migration-session-audit", "alpha", "0", "101"), "invalid session audit limit"),
            ):
                self.cli(*args, expected=1, contains=message, **env)
            definition = Path(directory) / "migration.json"
            for mode in ("preview", "dry-run", "apply"):
                command = f"database-migration-{mode}"
                self.cli(command, "alpha", expected=1, contains="migration definition file required", **env)
                self.cli(command, "alpha", definition, expected=1, contains="migration definition unavailable", **env)
                for invalid in ("{", '{"unexpected":true}', '{} {}', " " * (128 * 1024 + 1)):
                    definition.write_text(invalid, encoding="utf-8")
                    self.cli(command, "alpha", definition, expected=1, contains="invalid migration definition", **env)
                definition.write_text('{"id":"fixture","version":1,"table":"widgets"}', encoding="utf-8")
                self.cli(command, "alpha", definition, expected=1, contains="relational storage unavailable", **env)
                definition.unlink()

    def test_legacy_import_cli_read_only(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "legacy.sqlite"
            connection = sqlite3.connect(path)
            try:
                connection.execute("CREATE TABLE projects (id TEXT PRIMARY KEY, active INTEGER NOT NULL)")
                connection.executemany("INSERT INTO projects VALUES (?, ?)", [("alpha", 1), ("beta", 1), ("disabled", 0)])
                connection.execute("CREATE TABLE plugin_table_rows (project_id TEXT, table_name TEXT, rows_json TEXT, PRIMARY KEY(project_id, table_name))")
                connection.executemany("INSERT INTO plugin_table_rows VALUES (?, ?, ?)",
                                       [("alpha", f"table_{i:03d}", '[{"name":"東京"}]') for i in range(101)]
                                       + [("alpha", "z_invalid", "{"), ("beta", "private", "[]")])
                connection.commit()
            finally:
                connection.close()
            original = path.read_bytes()
            env = dict(PROJECTS_FILE=str(path), BRAIN_DATABASE_DSN="", BRAIN_DATABASE_IMPORT_OFFLINE="1")
            first = json.loads(self.cli("database-import-inventory", "alpha", **env))
            self.assertEqual(len(first["tables"]), 100)
            self.assertEqual(first["tables"][0], {"table": "table_000", "bytes": len('[{"name":"東京"}]'.encode("utf-8"))})
            self.assertEqual(first["next"], "table_099")
            second = json.loads(self.cli("database-import-inventory", "alpha", first["next"], **env))
            self.assertEqual([item["table"] for item in second["tables"]], ["table_100", "z_invalid"])
            self.assertNotIn("next", second)
            beta = json.loads(self.cli("database-import-inventory", "beta", **env))
            self.assertEqual(beta["tables"], [{"table": "private", "bytes": 2}])
            self.cli("database-import-inventory", "disabled", expected=1, contains="active project required", **env)
            self.cli("database-import-inventory", "alpha", "x" * 1025, expected=1, contains="legacy inventory unavailable", **env)
            self.cli("database-import-inventory", "alpha", "a", "extra", expected=1, contains="usage:", **env)
            self.cli("database-import-snapshot", "alpha", "private", "target", expected=1,
                     contains="legacy snapshot missing, malformed, or exceeds import limits", **env)
            self.cli("database-import-snapshot", "alpha", "z_invalid", "target", expected=1,
                     contains="legacy snapshot missing, malformed, or exceeds import limits", **env)
            self.cli("database-import-snapshot", "alpha", "table_000", "bad.target", expected=1,
                     contains="invalid database identifier", **env)
            self.cli("database-import-snapshot", "alpha", "table_000", "target", expected=1,
                     contains="relational storage unavailable", **env)
            mapping = Path(directory) / "mapping.json"
            args = ("database-import-resumable", "alpha", "table_000", "target", mapping)
            self.cli(*args, expected=1, contains="offline import required",
                     **dict(env, BRAIN_DATABASE_IMPORT_OFFLINE="0"))
            self.cli(*args, expected=1, contains="mapping file unavailable", **env)
            for invalid in ("{", '{"unexpected":true}', '{} {}', " " * (128 * 1024 + 1)):
                mapping.write_text(invalid, encoding="utf-8")
                self.cli(*args, expected=1, contains="invalid mapping file", **env)
            mapping.write_text('{"identity_mode":"position","fields":[]}', encoding="utf-8")
            self.cli(*args, expected=1, contains="relational storage unavailable", **env)
            self.assertEqual(path.read_bytes(), original, "legacy import or inventory modified the source")

    def test_neuron_cli_rejects_invalid_configuration(self):
        self.cli("neuron", expected=1, contains="usage: brain neuron connect")
        self.cli("neuron", "unknown", expected=1, contains="usage:")
        self.cli("neuron", "connect", "--unknown", expected=1, contains="flag provided but not defined")
        self.cli("neuron", "connect", expected=1, contains="neuron connect requires")
        args = ("neuron", "connect", "--brain", "127.0.0.1:1234", "--id", "fixture",
                "--cert", str(Path(self.temp.name) / "missing.pem"), "--key", str(Path(self.temp.name) / "missing.key"),
                "--ca", str(Path(self.temp.name) / "missing-ca.pem"), "--server-name", "brain.test")
        self.cli(*args, expected=1, contains="no such file")
        self.cli(*args, "--slots", "0", expected=1, contains="neuron connect requires")
        self.cli(*args, "--slots", "9", expected=1, contains="neuron connect requires")
        self.cli(*args, "extra", expected=1, contains="neuron connect requires")


if __name__ == "__main__":
    unittest.main()
