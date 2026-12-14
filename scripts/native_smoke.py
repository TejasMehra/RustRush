#!/usr/bin/env python3
"""Exercise a packaged native RustRush binary without running project code."""

import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile


def main():
    if len(sys.argv) != 3:
        raise ValueError("usage: native_smoke.py RELEASE_DIR VERSION")
    release_dir, version = Path(sys.argv[1]).resolve(), sys.argv[2]
    systems = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}
    architectures = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}
    system = systems.get(platform.system())
    arch = architectures.get(platform.machine().lower())
    if not system or not arch:
        raise ValueError("unsupported native smoke-test platform")
    suffix = "zip" if system == "windows" else "tar.gz"
    executable = "rustrush.exe" if system == "windows" else "rustrush"
    archive_path = release_dir / f"rustrush_{version}_{system}_{arch}.{suffix}"
    print(f"Testing native {system}/{arch} package", flush=True)
    with tempfile.TemporaryDirectory(prefix="rustrush-native-smoke-") as tmp:
        root = Path(tmp)
        binary = root / executable
        if system == "windows":
            with zipfile.ZipFile(archive_path) as archive:
                binary.write_bytes(archive.read(executable))
        else:
            with tarfile.open(archive_path, "r:gz") as archive:
                source = archive.extractfile(executable)
                if source is None:
                    raise ValueError("missing packaged executable")
                binary.write_bytes(source.read())
            os.chmod(binary, 0o755)

        def run(*args, expected=0, contains=None, cwd=root):
            result = subprocess.run([str(binary), *args], cwd=cwd, input="", text=True,
                                    stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=120)
            if result.returncode != expected or (contains and contains not in result.stdout):
                message = f"{args}: exit {result.returncode}\n{result.stdout}"
                print(message, file=sys.stderr, flush=True)
                raise RuntimeError(message)
            print(f"PASS: {' '.join(args)}", flush=True)

        run("--version", contains=version)
        run("version", contains=version)
        run("--help", contains="RustRush")
        run("http", "--help", contains="http demo")
        run("demo", "--help", contains="iterations")
        run("http", "demo", "--help", contains="generator-cpus")
        if shutil.which("rustc"):
            run("doctor", contains="Rust compiler", cwd=release_dir)
        else:
            run("doctor", expected=1, contains="Rust is not ready", cwd=release_dir)
        (root / "main.py").write_text("raise RuntimeError('init must not run code')\n")
        (root / "candidate.rs").write_text("fn main() {}\n")
        (root / "input.json").write_text("{}\n")
        run("init", "--input", "input.json", contains="rustrush compare --allow-execute")
        json.loads((root / "rustrush.json").read_text())
        run("compare", expected=1, contains="--allow-execute")
        run("http", "demo", expected=1, contains="--allow-execute")
        if shutil.which("rustc"):
            for name, options, iterations, repetitions in (
                ("default", (), 16000000, 5),
                ("explicit", ("--iterations", "10000", "--repetitions", "3"), 10000, 3),
            ):
                output = root / name
                run("demo", *options, "--out", str(output))
                report = json.loads((output / "latest.json").read_text())
                if (report["correctness"] != "PASSED_FOR_CHECKSUM" or report["iterations"] != iterations
                        or len(report["measurements"]) != 2
                        or any(len(m["samples"]) != repetitions for m in report["measurements"])):
                    details = [(m["name"], m["status"], len(m["samples"]), m.get("error", ""))
                               for m in report["measurements"]]
                    message = (f"{name} executable demo: correctness={report['correctness']}, "
                               f"iterations={report['iterations']}, measurements={details}")
                    print(message, file=sys.stderr, flush=True)
                    raise ValueError(message)
                print(f"PASS: {name} executable demo correctness and settings", flush=True)
        else:
            print("SKIP: executable workload (rustc unavailable)", flush=True)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as exc:
        sys.exit(f"native smoke: {exc}")
