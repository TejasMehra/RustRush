import contextlib
import io
from pathlib import Path
import shutil
import struct
import tarfile
import unittest
from unittest.mock import patch

import release


class ReleaseTest(unittest.TestCase):
    def setUp(self):
        self.root = Path.cwd() / ".release-test-fixtures"
        self.root.mkdir()
        self.addCleanup(shutil.rmtree, self.root)
        self.output = self.root / "output"

    @staticmethod
    def fake_build(command, cwd, env, check):
        data = bytearray(128)
        if env["GOOS"] == "linux":
            data[:6] = b"\x7fELF\x02\x01"
            struct.pack_into("<H", data, 18, 62 if env["GOARCH"] == "amd64" else 183)
        elif env["GOOS"] == "darwin":
            data[:4] = b"\xcf\xfa\xed\xfe"
            struct.pack_into("<I", data, 4, 0x01000007 if env["GOARCH"] == "amd64" else 0x0100000C)
        else:
            data[:2] = b"MZ"
            struct.pack_into("<I", data, 60, 64)
            data[64:68] = b"PE\0\0"
            struct.pack_into("<H", data, 68, 0x8664 if env["GOARCH"] == "amd64" else 0xAA64)
        binary = Path(command[command.index("-o") + 1])
        binary.write_bytes(data)
        binary.chmod(0o755)

    def build(self):
        with patch.object(release.subprocess, "run", side_effect=self.fake_build), contextlib.redirect_stdout(io.StringIO()):
            release.build(self.output, "v1.2.3", "abc", "2026-01-02T03:04:05Z")

    def update_sums(self):
        names = sorted(release.artifact("v1.2.3", os_name, arch) for os_name, arch in release.TARGETS)
        (self.output / "SHA256SUMS").write_text(
            "".join(f"{release.digest(self.output / name)}  {name}\n" for name in names), encoding="ascii"
        )

    def test_build_and_verify_detects_checksum_corruption(self):
        self.build()
        archive = self.output / release.artifact("v1.2.3", "linux", "amd64")
        with archive.open("ab") as target:
            target.write(b"corruption")
        with self.assertRaisesRegex(ValueError, "SHA256SUMS"):
            release.verify(self.output, "v1.2.3")

    def test_verify_rejects_extra_archive_member_even_with_updated_checksum(self):
        self.build()
        archive_path = self.output / release.artifact("v1.2.3", "linux", "amd64")
        with tarfile.open(archive_path, "w:gz") as archive:
            info = tarfile.TarInfo("unexpected")
            archive.addfile(info, io.BytesIO())
        self.update_sums()
        with self.assertRaisesRegex(ValueError, "unexpected members"):
            release.verify(self.output, "v1.2.3")

    def test_rejects_wrong_architecture(self):
        data = bytearray(20)
        data[:6] = b"\x7fELF\x02\x01"
        struct.pack_into("<H", data, 18, 62)
        with self.assertRaisesRegex(ValueError, "linux/arm64"):
            release.check_binary(data, "linux", "arm64")

    def test_refuses_existing_output_and_unsafe_version(self):
        self.output.mkdir()
        (self.output / "keep").write_text("keep")
        with self.assertRaisesRegex(ValueError, "must be empty"):
            release.build(self.output, "v1.2.3", "abc", "2026-01-02T03:04:05Z")
        self.assertEqual((self.output / "keep").read_text(), "keep")
        with self.assertRaises(Exception):
            release.safe_value("../bad")


if __name__ == "__main__":
    unittest.main()
