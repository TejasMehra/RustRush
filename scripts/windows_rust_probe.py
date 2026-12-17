"""Check the hosted Windows Rust toolchain before time-limited workload tests."""

import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

expected = Path(os.environ["VCToolsInstallDir"]) / "bin/Hostx64/x64/link.exe"
linker = shutil.which("link.exe")
if not linker or not expected.samefile(linker):
    raise SystemExit(f"Expected MSVC linker {expected}, found {linker}")

# Exercise cold compiler and linker startup separately from the CLI deadlines.
with tempfile.TemporaryDirectory() as directory:
    exe = Path(directory) / "probe.exe"
    start = time.monotonic()
    subprocess.run(
        ["rustc", "--edition=2021", "--crate-name", "probe", "-", "-o", exe],
        input=b"fn main() {}",
        check=True,
        timeout=90,
    )
    subprocess.run([exe], check=True, timeout=10)
    print(f"Rust compile, link and launch took {time.monotonic() - start:.2f}s")
