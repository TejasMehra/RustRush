#!/usr/bin/env python3
"""Build or verify RustRush release archives with Python 3 and the Go toolchain.

  python3 scripts/release.py build --version v1.2.3 --commit SHA \
      --date 2026-01-02T03:04:05Z --output release-output
  python3 scripts/release.py verify --version v1.2.3 --output release-output

The output directory must be empty for a build. Verification checks the exact
file set, checksums, archive members, executable formats and bundled documents.
"""

import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
TARGETS = [(os_name, arch) for os_name in ("darwin", "linux", "windows") for arch in ("amd64", "arm64")]


def safe_value(value):
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._+-]*", value):
        raise argparse.ArgumentTypeError("must contain only letters, digits, '.', '_', '+', or '-'")
    return value


def safe_date(value):
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z", value):
        raise argparse.ArgumentTypeError("must be UTC in YYYY-MM-DDTHH:MM:SSZ format")
    return value


def artifact(version, os_name, arch):
    suffix = "zip" if os_name == "windows" else "tar.gz"
    return f"rustrush_{version}_{os_name}_{arch}.{suffix}"


def digest(path):
    hasher = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            hasher.update(chunk)
    return hasher.hexdigest()


def check_binary(data, os_name, arch):
    if os_name == "linux":
        expected = 62 if arch == "amd64" else 183
        valid = len(data) >= 20 and data[:6] == b"\x7fELF\x02\x01" and struct.unpack_from("<H", data, 18)[0] == expected
    elif os_name == "darwin":
        expected = 0x01000007 if arch == "amd64" else 0x0100000C
        valid = len(data) >= 8 and data[:4] == b"\xcf\xfa\xed\xfe" and struct.unpack_from("<I", data, 4)[0] == expected
    else:
        expected = 0x8664 if arch == "amd64" else 0xAA64
        valid = len(data) >= 64 and data[:2] == b"MZ"
        if valid:
            offset = struct.unpack_from("<I", data, 60)[0]
            valid = offset + 6 <= len(data) and data[offset:offset + 4] == b"PE\0\0" and struct.unpack_from("<H", data, offset + 4)[0] == expected
    if not valid:
        raise ValueError(f"invalid executable for {os_name}/{arch}")


def verify(output, version):
    names = {artifact(version, os_name, arch) for os_name, arch in TARGETS}
    if {p.name for p in output.iterdir()} != names | {"SHA256SUMS"}:
        raise ValueError("unexpected or missing output files")
    expected_sums = "".join(f"{digest(output / name)}  {name}\n" for name in sorted(names))
    if (output / "SHA256SUMS").read_text(encoding="ascii") != expected_sums:
        raise ValueError("SHA256SUMS does not match the archives")
    documents = {
        "LICENSE": (ROOT / "LICENSE").read_bytes(),
        "THIRD_PARTY_NOTICES.txt": (ROOT / "cmd" / "rustrush" / "THIRD_PARTY_NOTICES.txt").read_bytes(),
        "GETTING_STARTED.txt": (ROOT / "packaging" / "GETTING_STARTED.txt").read_bytes(),
    }
    for os_name, arch in TARGETS:
        name = artifact(version, os_name, arch)
        executable = "rustrush.exe" if os_name == "windows" else "rustrush"
        expected = set(documents) | {executable}
        if os_name == "windows":
            with zipfile.ZipFile(output / name) as archive:
                entries = archive.infolist()
                if len(entries) != len(expected) or {entry.filename for entry in entries} != expected:
                    raise ValueError(f"unexpected members in {name}")
                if any(entry.is_dir() or (entry.external_attr >> 16) & 0o170000 != 0o100000 for entry in entries):
                    raise ValueError(f"non-regular member in {name}")
                files = {entry.filename: archive.read(entry) for entry in entries}
        else:
            with tarfile.open(output / name, "r:gz") as archive:
                entries = archive.getmembers()
                if len(entries) != len(expected) or {entry.name for entry in entries} != expected:
                    raise ValueError(f"unexpected members in {name}")
                if any(not entry.isfile() for entry in entries):
                    raise ValueError(f"non-regular member in {name}")
                if not next(entry for entry in entries if entry.name == executable).mode & 0o111:
                    raise ValueError(f"executable lacks execute permission in {name}")
                files = {entry.name: archive.extractfile(entry).read() for entry in entries}
        for doc, content in documents.items():
            if files[doc] != content:
                raise ValueError(f"{doc} differs from source in {name}")
        check_binary(files[executable], os_name, arch)
        print(f"verified {name}")
    print("verified SHA256SUMS")


def build(output, version, commit, date):
    output.mkdir(parents=True, exist_ok=True)
    if any(output.iterdir()):
        raise ValueError("output directory must be empty")
    staging = output / ".build"
    staging.mkdir()
    try:
        for os_name, arch in TARGETS:
            executable = "rustrush.exe" if os_name == "windows" else "rustrush"
            binary = staging / executable
            env = os.environ.copy()
            env.update(GOOS=os_name, GOARCH=arch, CGO_ENABLED="0")
            flags = f"-s -w -X main.version={version} -X main.commit={commit} -X main.buildDate={date}"
            print(f"building {os_name}/{arch}", flush=True)
            subprocess.run(
                ["go", "build", "-trimpath", "-buildvcs=false", "-ldflags", flags, "-o", str(binary.resolve()), "./cmd/rustrush"],
                cwd=ROOT, env=env, check=True,
            )
            members = [
                (binary, executable),
                (ROOT / "LICENSE", "LICENSE"),
                (ROOT / "cmd" / "rustrush" / "THIRD_PARTY_NOTICES.txt", "THIRD_PARTY_NOTICES.txt"),
                (ROOT / "packaging" / "GETTING_STARTED.txt", "GETTING_STARTED.txt"),
            ]
            destination = output / artifact(version, os_name, arch)
            if os_name == "windows":
                with zipfile.ZipFile(destination, "w", compression=zipfile.ZIP_DEFLATED) as archive:
                    for source, name in members:
                        archive.write(source, name)
            else:
                with tarfile.open(destination, "w:gz") as archive:
                    for source, name in members:
                        archive.add(source, arcname=name)
            binary.unlink()
    finally:
        shutil.rmtree(staging)
    names = sorted(artifact(version, os_name, arch) for os_name, arch in TARGETS)
    (output / "SHA256SUMS").write_text(
        "".join(f"{digest(output / name)}  {name}\n" for name in names), encoding="ascii"
    )
    verify(output, version)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    subparsers = parser.add_subparsers(dest="command", required=True)
    for command in ("build", "verify"):
        sub = subparsers.add_parser(command)
        sub.add_argument("--version", required=True, type=safe_value)
        sub.add_argument("--output", required=True, type=Path)
        if command == "build":
            sub.add_argument("--commit", required=True, type=safe_value)
            sub.add_argument("--date", required=True, type=safe_date)
    args = parser.parse_args()
    if args.command == "build":
        build(args.output, args.version, args.commit, args.date)
    else:
        verify(args.output, args.version)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.CalledProcessError, tarfile.TarError, zipfile.BadZipFile) as exc:
        sys.exit(f"release: {exc}")
