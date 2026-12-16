"""Create test inputs in the caller's temporary directory using the packaged FFmpeg."""

import os
import sys
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[2]


def generate_samples(binary, folder):
    app_bin = binary.resolve().parent
    windows = os.name == "nt"
    resources = app_bin.parent / "Resources" if sys.platform == "darwin" else app_bin
    ffmpeg = resources / "media/bin" / ("ffmpeg.exe" if windows else "ffmpeg")
    subprocess.run(["go", "run", "./internal/testmedia/generate", ffmpeg, folder],
                   cwd=ROOT, check=True, timeout=180)
