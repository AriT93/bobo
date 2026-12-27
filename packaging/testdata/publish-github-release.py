"""Run the release publisher against Forgejo and GitHub loopback stubs."""

import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import threading
import unittest
from urllib.parse import parse_qs, urlsplit

ROOT = Path(__file__).resolve().parents[2]
TAG = "v1.2.3"
FORGEJO = "/forgejo/api/v1/repos/bobo/bobo/releases"
GITHUB = "/github/repos/AriT93/bobo"
RELEASE = f"{GITHUB}/releases"
UPLOAD = "/uploads/repos/AriT93/bobo/releases/7/assets"
FJ_TOKEN = "fixture-forgejo-token"
GH_TOKEN = "fixture-github-token"
PROVENANCE = "bobo-1.2.3.intoto.jsonl"
PAYLOAD = "bobo-1.2.3.tar.gz"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def run(*args, cwd, env=None):
    return subprocess.run(
        args, cwd=cwd, env=env, check=True, text=True, capture_output=True
    ).stdout.strip()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def reply(self, status, value):
        data = value if isinstance(value, bytes) else json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.handle_api()

    def do_POST(self):
        self.handle_api()

    def do_PATCH(self):
        self.handle_api()

    def handle_api(self):
        state = self.server.state
        request = urlsplit(self.path)
        path = request.path
        query = parse_qs(request.query)
        auth = f"token {FJ_TOKEN}" if path.startswith("/forgejo/") else f"Bearer {GH_TOKEN}"
        if self.headers.get("Authorization") != auth:
            self.reply(401, {})
            return
        state.calls.append((self.command, path))
        if self.command in ("POST", "PATCH"):
            data = self.rfile.read(int(self.headers["Content-Length"]))
            if self.command == "POST" and path == RELEASE and state.release is None:
                state.creation = json.loads(data)
                state.release = {**state.creation, "id": 7}
                self.reply(201, state.release)
            elif self.command == "POST" and path == UPLOAD and state.release is not None:
                name = query["name"][0]
                if name == state.upload_failure:
                    self.reply(503, {})
                    return
                if name in state.github_assets:
                    self.reply(422, {})
                    return
                state.github_assets[name] = data
                asset = state.asset(name)
                if name == state.bad_upload_digest:
                    asset["digest"] = "sha256:" + "0" * 64
                self.reply(201, asset)
            elif self.command == "PATCH" and path == f"{RELEASE}/7" and state.release:
                state.assets_at_publication = state.github_assets.copy()
                state.release.update(json.loads(data))
                self.reply(200, state.release)
            else:
                self.reply(404, {})
        elif path == FORGEJO:
            page = query.get("page")
            if page == ["1"]:
                self.reply(200, [{"tag_name": "v0.0.1"}])
                return
            names = list(state.forgejo_assets)
            assets = [
                {
                    "name": name,
                    "type": "attachment",
                    "uuid": f"00000000-0000-4000-8000-{index:012x}",
                }
                for index, name in enumerate(names)
            ]
            self.reply(200, [{
                "tag_name": TAG,
                "draft": state.draft,
                "prerelease": state.prerelease,
                "assets": assets,
            }])
        elif path.startswith("/forgejo/attachments/00000000-0000-4000-8000-"):
            index = int(path.rsplit("-", 1)[1], 16)
            names = list(state.forgejo_assets)
            if index >= len(names):
                self.reply(404, {})
            else:
                self.reply(200, state.forgejo_assets[names[index]])
        elif path == f"{GITHUB}/git/ref/tags/{TAG}":
            if state.tag_missing:
                self.reply(404, {})
            else:
                self.reply(200, {"object": {"type": "tag", "sha": "a" * 40}})
        elif path == f"{GITHUB}/git/tags/{'a' * 40}":
            self.reply(200, {"object": {"type": "commit", "sha": state.github_commit}})
        elif path == RELEASE:
            if query == {"per_page": ["100"], "page": ["1"]}:
                self.reply(200, [{"tag_name": f"v0.0.{i}"} for i in range(100)])
            elif query == {"per_page": ["100"], "page": ["2"]}:
                self.reply(200, [] if state.release is None else [state.release])
            else:
                self.reply(400, {})
        elif path == f"{RELEASE}/7/assets":
            self.reply(200, [state.asset(name) for name in state.github_assets])
        elif path.startswith(f"{RELEASE}/assets/"):
            if self.headers.get("Accept") != "application/octet-stream":
                self.reply(406, {})
                return
            index = int(path.rsplit("/", 1)[1])
            self.reply(200, list(state.github_assets.values())[index - 1])
        else:
            self.reply(404, {})


class ReleaseTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(temp.cleanup)
        cls.root = Path(temp.name)
        packaging = cls.root / "packaging"
        packaging.mkdir()
        cls.script = packaging / "publish-github-release.sh"
        shutil.copy(ROOT / "packaging" / cls.script.name, cls.script)
        shutil.copy(ROOT / "packaging" / "verify-release.sh", packaging)
        tool = cls.root / "internal/tools/provenance"
        shutil.copytree(ROOT / "internal/tools/provenance", tool)

        def git(*args):
            return run("git", "-c", "user.name=Release Test", "-c",
                       "user.email=release@example.test", "-c",
                       "commit.gpgsign=false", "-c", "tag.gpgsign=false",
                       *args, cwd=cls.root)

        git("init", "-q")
        changelog = cls.root / "CHANGELOG.md"
        changelog.write_text(
            "## [Unreleased]\n\n## [1.2.3] - 2026-12-19\n\n"
            "### Changed\n\n- Tagged changes (#201) and more (#202).\n\n"
            "## [1.2.2]\n\n- Older changes.\n"
        )
        git("add", changelog.name)
        git("commit", "-qm", "Release")
        git("tag", "-am", "Release", TAG)
        cls.commit = git("rev-parse", "HEAD")
        changelog.write_text("## [1.2.3]\n\nWrong checkout notes.\n")
        git("commit", "-qam", "Update main")

        key = cls.root / "key"
        run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", str(key), cwd=cls.root)
        (packaging / "allowed_signers").write_text(
            "arit93@gmail.com " + key.with_suffix(".pub").read_text()
        )
        assets = cls.root / "fixture-assets"
        assets.mkdir()
        (assets / PAYLOAD).write_bytes(b"release payload\n")
        for suffix in ("-linux-amd64.tar.gz", "-linux-amd64.cdx.json", ".pkg"):
            (assets / f"bobo-engine-1.2.3{suffix}").write_bytes(b"engine payload\n")
        env = {
            **os.environ,
            "GO111MODULE": "off", "GOWORK": "off", "GOFLAGS": "",
            "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off",
        }
        run(
            "go", "run", ".", "-dir", str(assets), "-out", str(assets / PROVENANCE),
            "-tag", TAG, "-commit", cls.commit, "-repo", "https://example.test/bobo",
            "-builder", "https://example.test/ci", "-invocation", "https://example.test/run",
            "-started", "2026-12-19T00:00:00Z", "-finished", "2026-12-19T00:01:00Z",
            "-go-version", "go1.27.5", "-goflags=-trimpath", "-ldflags=-s", "-cgo-enabled", "0",
            cwd=tool, env=env,
        )
        manifest = assets / "SHA256SUMS"
        manifest.write_text("".join(
            f"{digest(asset.read_bytes())}  ./{asset.name}\n" for asset in sorted(assets.iterdir())
        ))
        run("ssh-keygen", "-Y", "sign", "-n", "file", "-f", str(key), str(manifest), cwd=cls.root)
        cls.fixture_assets = {asset.name: asset.read_bytes() for asset in sorted(assets.iterdir())}

        # Intercept curl to verify that each token travels only in a 0600 header.
        cls.bin = cls.root / "bin"
        cls.bin.mkdir()
        curl = cls.bin / "curl"
        curl.write_text(
            f"#!{sys.executable}\n"
            "import os, pathlib, stat, sys\n"
            f"tokens = ({FJ_TOKEN!r}, {GH_TOKEN!r})\n"
            "args = sys.argv[1:]\n"
            "assert all(token not in value for token in tokens for value in args + list(os.environ.values()))\n"
            "header = next(pathlib.Path(arg[1:]) for arg in args if arg.startswith('@') and arg.endswith('-header'))\n"
            "assert stat.S_IMODE(header.stat().st_mode) == 0o600\n"
            f"os.execv({shutil.which('curl')!r}, ['curl', *args])\n"
        )
        curl.chmod(0o700)

    def setUp(self):
        self.forgejo_assets = self.fixture_assets.copy()
        self.github_commit = self.commit
        self.github_assets = {}
        self.calls = []
        self.creation = None
        self.release = None
        self.assets_at_publication = None
        self.upload_failure = None
        self.bad_upload_digest = None
        self.draft = False
        self.prerelease = False
        self.tag_missing = False
        self.digests_missing = set()
        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        server.state = self
        self.url = f"http://127.0.0.1:{server.server_port}"
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)

    def asset(self, name):
        return {
            "id": list(self.github_assets).index(name) + 1,
            "name": name,
            "state": "uploaded",
            "digest": None if name in self.digests_missing else f"sha256:{digest(self.github_assets[name])}",
        }

    def publish(self, *, success=True, token=GH_TOKEN):
        env = {
            **os.environ,
            "PATH": str(self.bin) + os.pathsep + os.environ["PATH"],
            "API_URL": self.url + "/forgejo/api/v1",
            "REPOSITORY": "bobo/bobo",
            "TOKEN": FJ_TOKEN,
            "GH_RELEASE_TOKEN": token,
            "GH_RELEASE_API_URL": self.url + "/github",
            "GH_RELEASE_UPLOAD_URL": self.url + "/uploads",
            "GH_RELEASE_MIRROR_WAIT": "0",
            "NO_PROXY": "127.0.0.1",
            "no_proxy": "127.0.0.1",
        }
        result = subprocess.run(
            ["bash", str(self.script), TAG], cwd=self.root, env=env,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=30
        )
        self.assertNotIn(FJ_TOKEN, result.stdout)
        self.assertNotIn(GH_TOKEN, result.stdout)
        self.assertEqual(result.returncode == 0, success, result.stdout)
        return result.stdout

    def assert_no_github_calls(self):
        self.assertTrue(all(path.startswith("/forgejo/") for _, path in self.calls))

    def test_missing_token_skips(self):
        self.assertEqual(self.publish(token=""), "Skipping GitHub release because GH_RELEASE_TOKEN is missing.\n")
        self.assertEqual(self.calls, [])

    def test_draft_refused(self):
        self.draft = True
        self.assertIn("must be published", self.publish(success=False))
        self.assert_no_github_calls()

    def test_prerelease_refused(self):
        self.prerelease = True
        self.assertIn("prerelease", self.publish(success=False))
        self.assert_no_github_calls()

    def test_missing_signature_refused(self):
        del self.forgejo_assets["SHA256SUMS.sig"]
        self.assertIn("missing SHA256SUMS.sig", self.publish(success=False))
        self.assert_no_github_calls()

    def test_verify_failure_aborts(self):
        self.forgejo_assets["bobo-engine-1.2.3-linux-amd64.tar.gz"] = b"changed"
        self.assertIn("failed verification", self.publish(success=False))
        self.assert_no_github_calls()

    def test_tag_mismatch(self):
        self.github_commit = "b" * 40
        self.assertIn(f"expected {self.commit}", self.publish(success=False))
        self.assertFalse(any(method == "POST" for method, _ in self.calls))

    def test_tag_missing(self):
        self.tag_missing = True
        self.assertIn("missing on GitHub after waiting for the mirror", self.publish(success=False))
        self.assertFalse(any(method == "POST" for method, _ in self.calls))

    def test_create_and_idempotent_rerun(self):
        self.publish()
        self.assertEqual(self.github_assets, self.forgejo_assets)
        self.assertTrue(self.creation["draft"])
        self.assertNotIn("make_latest", self.creation)
        self.assertEqual(self.assets_at_publication, self.forgejo_assets)
        self.assertEqual(self.calls[-1], ("PATCH", f"{RELEASE}/7"))
        self.assertEqual(self.release["tag_name"], TAG)
        self.assertEqual(self.release["target_commitish"], self.commit)
        self.assertEqual(self.release["name"], "bobo 1.2.3")
        self.assertFalse(self.release["draft"])
        self.assertEqual(self.release["make_latest"], "true")
        notes = self.release["body"]
        self.assertIn("Tagged changes and more.", notes)
        self.assertIn("Verify a download", notes)
        for text in ("#201", "#202", "Wrong checkout", "Older changes"):
            self.assertNotIn(text, notes)

        self.calls.clear()
        self.digests_missing.add(PAYLOAD)
        self.publish()
        asset_id = self.asset(PAYLOAD)["id"]
        self.assertIn(("GET", f"{RELEASE}/assets/{asset_id}"), self.calls)
        self.assertTrue(all(method == "GET" for method, _ in self.calls))

    def test_resume_partial_release(self):
        self.publish()
        del self.github_assets[PAYLOAD]
        self.calls.clear()
        self.publish()
        self.assertEqual(self.github_assets, self.forgejo_assets)
        self.assertEqual([call for call in self.calls if call[0] != "GET"], [("POST", UPLOAD)])

    def test_failed_upload_leaves_draft_and_retry_resumes(self):
        self.upload_failure = PAYLOAD
        self.publish(success=False)
        self.assertTrue(self.release["draft"])
        self.assertTrue(self.github_assets)
        self.assertNotIn(PAYLOAD, self.github_assets)
        self.assertIsNone(self.assets_at_publication)
        missing = len(self.forgejo_assets) - len(self.github_assets)

        self.upload_failure = None
        self.calls.clear()
        self.publish()
        self.assertFalse(self.release["draft"])
        self.assertEqual(self.assets_at_publication, self.forgejo_assets)
        self.assertEqual(
            [call for call in self.calls if call[0] != "GET"],
            [("POST", UPLOAD)] * missing + [("PATCH", f"{RELEASE}/7")],
        )

    def test_bad_upload_digest_leaves_draft(self):
        self.bad_upload_digest = PAYLOAD
        self.assertIn("SHA-256 mismatch", self.publish(success=False))
        self.assertTrue(self.release["draft"])
        self.assertIsNone(self.assets_at_publication)

    def test_digest_mismatch_fails_before_upload(self):
        self.publish()
        self.github_assets[PAYLOAD] = b"wrong"
        del self.github_assets[PROVENANCE]
        for with_digest in (True, False):
            with self.subTest(with_digest=with_digest):
                if not with_digest:
                    self.digests_missing.add(PAYLOAD)
                self.calls.clear()
                self.assertIn("SHA-256 mismatch", self.publish(success=False))
                self.assertFalse(any(method == "POST" for method, _ in self.calls))


if __name__ == "__main__":
    unittest.main()
