#!/usr/bin/env python3
"""Exercise the rebrand command in an isolated copy of its inputs."""

import json
from pathlib import Path
import shutil
import struct
import zlib
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class BrandTests(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.repo = Path(scratch.name) / "checkout"
        for folder in ("scripts", "branding"):
            (self.repo / folder).mkdir(parents=True, exist_ok=True)
        shutil.copy(ROOT / "scripts/brand.py", self.repo / "scripts")
        shutil.copytree(ROOT / "branding", self.repo / "branding", dirs_exist_ok=True)
        self.alternate = Path(scratch.name) / "other brand"
        shutil.copytree(self.repo / "branding", self.alternate)
        self.manifest = self.alternate / "brand.json"
        self.brand = json.loads(self.manifest.read_text())
        self.brand.update(displayName='Birch & "Stone"', shortName="Birch", wordmark="B")
        self.manifest.write_text(json.dumps(self.brand))

    def command(self, *args):
        return subprocess.run([sys.executable, str(self.repo / "scripts/brand.py"), *args],
                              cwd=self.repo, text=True, capture_output=True, check=False)

    def test_rebrand_escapes_names_and_becomes_the_current_manifest(self):
        apply = self.command("--manifest", str(self.manifest))
        self.assertEqual(apply.returncode, 0, apply.stderr)
        self.assertEqual(self.command("--check").returncode, 0)
        self.assertIn("Brand outputs are current.", self.command().stdout)

        ui = self.repo / "agent-jk/ui"
        rendered = (ui / "index.html").read_text()
        self.assertIn("<title>Birch &amp; &quot;Stone&quot;</title>", rendered)
        package = json.loads((ui / "public/manifest.webmanifest").read_text())
        self.assertEqual(package["name"], self.brand["displayName"])
        self.assertEqual(package["start_url"], "/")
        generated = (self.repo / "desktop/brand_generated.go").read_text()
        self.assertIn(r'Birch & \"Stone\"', generated)
        launcher = (self.repo / "desktop/karta.desktop").read_text()
        self.assertIn("Name=Birch", launcher)
        self.assertIn("\nExec=karta\nIcon=karta\n", launcher)
        self.assertEqual((self.repo / "desktop/icon-512.png").read_bytes(),
                         (ui / "public/icon-512.png").read_bytes())

    def test_invalid_assets_and_check_mode_leave_outputs_untouched(self):
        self.assertEqual(self.command().returncode, 0)
        index = self.repo / "agent-jk/ui/index.html"
        before = index.read_bytes()
        self.assertNotEqual(self.command("--check", "--manifest", str(self.manifest)).returncode, 0)
        self.assertEqual(index.read_bytes(), before)
        self.brand["icon512"] = "assets/icon-192.png"
        self.manifest.write_text(json.dumps(self.brand))
        result = self.command("--manifest", str(self.manifest))
        self.assertEqual(result.returncode, 1)
        self.assertIn("512 × 512", result.stderr)
        self.assertEqual(index.read_bytes(), before)
        self.assertEqual(self.command("--check").returncode, 0)

    def test_invalid_deflate_with_valid_chunk_crc_is_rejected(self):
        def chunk(kind, data):
            return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

        malformed = b"\x89PNG\r\n\x1a\n"
        malformed += chunk(b"IHDR", struct.pack(">II5B", 512, 512, 8, 6, 0, 0, 0))
        malformed += chunk(b"IDAT", b"this is not deflate")
        malformed += chunk(b"IEND", b"")
        (self.alternate / self.brand["icon512"]).write_bytes(malformed)
        result = self.command("--manifest", str(self.manifest))
        self.assertEqual(result.returncode, 1)
        self.assertIn("invalid compressed pixels", result.stderr)
        self.assertFalse((self.repo / "agent-jk/ui/index.html").exists())

    def test_duplicate_header_is_rejected(self):
        original = (self.alternate / self.brand["icon512"]).read_bytes()
        (self.alternate / self.brand["icon512"]).write_bytes(original[:33] + original[8:33] + original[33:])
        result = self.command("--manifest", str(self.manifest))
        self.assertEqual(result.returncode, 1)
        self.assertIn("invalid PNG chunks", result.stderr)
        self.assertFalse((self.repo / "desktop/icon-512.png").exists())


if __name__ == "__main__":
    unittest.main()
