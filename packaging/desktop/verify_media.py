"""Run only the media tools inside a staged or installed Fily desktop app."""

import argparse
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

from media import VERSION, VIPS_VERSION
from samples import ROOT, generate_samples
from vips_sdk import check_image_libraries


def verify_media(executable, *, require_ffmpeg_notices=None):
    executable = executable.resolve(strict=True)
    app_bin = executable.parent
    windows = os.name == "nt"
    macos = sys.platform == "darwin"
    if require_ffmpeg_notices is None:
        require_ffmpeg_notices = windows or macos
    media = app_bin.parent / "Resources/media" if macos else app_bin / "media"
    frameworks = None if windows else (app_bin.parent / "Frameworks" if macos else app_bin / "lib")
    system_path = str(Path(os.environ["SystemRoot"]) / "System32") if windows else "/usr/bin:/bin"
    # Mirror prepareMedia without inheriting any tools from the build machine.
    # On Windows the MinGW runtime DLLs live beside Fily.exe.
    path = os.pathsep.join([str(media / "bin"), str(app_bin), system_path])
    env = {**os.environ, "PATH": path, "VIPSHOME": str(media)}
    for key in ("DYLD_LIBRARY_PATH", "DYLD_FALLBACK_LIBRARY_PATH", "LD_LIBRARY_PATH", "LIBHEIF_PLUGIN_PATH"):
        env.pop(key, None)

    def run(tool, *args):
        path = media / "bin" / (tool + ".exe" if windows else tool)
        if tool == "vips" and not windows:
            path = app_bin / "vips"
        return subprocess.check_output([path, *args], env=env, timeout=60)

    check_image_libraries(media, frameworks)
    for name in ("LICENSE", "NOTICE"):
        if (media.parent / name).read_bytes() != (ROOT / name).read_bytes():
            raise ValueError(f"Missing or incorrect Fily {name}")
    if run("vips", "--version").strip() != f"vips-{VIPS_VERSION}".encode():
        raise ValueError("Unexpected libvips version")
    operations = run("vips", "-l")
    for op in ("jpegload", "pngload", "gifload", "tiffload", "webpload", "heifload"):
        if f"({op})".encode() not in operations:
            raise ValueError(f"Missing vips operation: {op}")
    if b"(pdfload)" in operations or b"(fwfft)" in operations:
        raise ValueError("Unexpected PDF or FFT support in libvips")

    dcraw_path = media / "bin" / ("dcraw_emu.exe" if windows else "dcraw_emu")
    if not dcraw_path.is_file():
        raise FileNotFoundError(f"Missing dcraw_emu binary: {dcraw_path}")
    for name in ("LICENSE.LGPL", "LICENSE.CDDL", "COPYRIGHT"):
        if not (media / "licenses" / "LibRaw" / name).is_file():
            raise FileNotFoundError(f"Missing LibRaw license file: {name}")
    dcraw_proc = subprocess.run([dcraw_path], env=env, capture_output=True, timeout=30)
    if dcraw_proc.returncode not in (0, 1) or b"dcraw_emu" not in (dcraw_proc.stdout + dcraw_proc.stderr):
        raise ValueError(f"Unexpected dcraw_emu output: rc={dcraw_proc.returncode}")

    for name in ("ffmpeg", "ffprobe"):
        version = run(name, "-version").decode()
        license_text = run(name, "-hide_banner", "-L").decode()
        if (not version.startswith(f"{name} version {VERSION.split('-')[0]}-Jellyfin ")
                or "--enable-nonfree" in version or "version 3 of the License" not in license_text):
            raise ValueError(f"Unexpected {name} build: {version}\n{license_text}")
    if require_ffmpeg_notices or (media / "FFmpeg.LICENSE").is_file():
        if "GNU GENERAL PUBLIC LICENSE" not in (media / "FFmpeg.LICENSE").read_text(encoding="utf-8"):
            raise ValueError("Missing GPL license")
        if VERSION not in (media / "FFmpeg.README").read_text(encoding="utf-8"):
            raise ValueError("Incorrect FFmpeg source notice")

    def codecs(path):
        result = run("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "json", path)
        return {s.get("codec_name") for s in json.loads(result)["streams"]}

    with tempfile.TemporaryDirectory() as tmp:
        samples = Path(tmp)
        generate_samples(executable, samples)
        photo = samples / "preview.jpg"
        video = samples / "preview.mp4"
        run("vips", "thumbnail", samples / "test.heic", photo, "240")
        if not photo.read_bytes().startswith(b"\xff\xd8"):
            raise ValueError("Failed HEIC preview")
        for suffix in ("png", "tif", "webp", "avif"):
            sample = photo.with_suffix("." + suffix)
            run("vips", "copy", photo, sample)
            run("vips", "thumbnail", sample, samples / f"{suffix}.jpg", "120")
        source = samples / "live.mov"
        if "hevc" not in codecs(source):
            raise ValueError("Expected an HEVC video fixture")
        run("ffmpeg", "-nostdin", "-v", "error", "-xerror", "-i", source, "-t", "0.25",
            "-map", "0:v:0", "-map", "0:a:0", "-vf", "scale=320:-2", "-c:v", "libx264",
            "-c:a", "aac", video)
        if codecs(video) != {"h264", "aac"}:
            raise ValueError("Failed HEVC to H.264/AAC transcode")
    print(f"Verified libvips {VIPS_VERSION}, HEIC, PNG, TIFF, WebP, AVIF and Jellyfin FFmpeg {VERSION} HEVC transcode.", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("executable", type=Path)
    verify_media(parser.parse_args().executable)
