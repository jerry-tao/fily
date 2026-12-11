"""Stage the upstream media tools for an offline installation."""

import gzip
import hashlib
import shutil
import subprocess
import tempfile
from pathlib import Path
from zipfile import ZipFile

FFMPEG = "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1"
VIPS = "https://github.com/libvips/build-win64-mxe/releases/download/v8.18.0"
HASHES = {
    "ffmpeg-darwin-arm64.gz": "8923876afa8db5585022d7860ec7e589af192f441c56793971276d450ed3bbfa",
    "ffprobe-darwin-arm64.gz": "d986a8ec7b030899fe66a8a288ed809a3543338705a3ce178cfb85869c5d80be",
    "darwin-arm64.LICENSE": "cb48bf09a11f5fb576cddb0431c8f5ed0a60157a9ec942adffc13907cbe083f2",
    "darwin-arm64.README": "05ba4b92c96605434b1aaae3eedf5a2c280c9607bf78ffca9a5b536d9af2dc6a",
    "ffmpeg-darwin-x64.gz": "929b375c1182d956c51f7ac25e0b2b0411fb01f6f407aa15c9758efeb4242106",
    "ffprobe-darwin-x64.gz": "d4da574d6e2e197bd259b47d69cf262df9e312af24ad960444f6d806d3d4c186",
    "darwin-x64.LICENSE": "2e1d16c72fd74e12063776371da757322f8b77589386532f4fd8634bde7de1af",
    "darwin-x64.README": "e88a0325f8e5b75210355e37341824f074d3cd82def2125be54c914b62848a36",
    "ffmpeg-win32-x64.gz": "8883a3dffbd0a16cf4ef95206ea05283f78908dbfb118f73c83f4951dcc06d77",
    "ffprobe-win32-x64.gz": "f309e6223ad89d2fe54bccd420a7709b66fd27540674e92309578ed491a43c8d",
    "win32-x64.LICENSE": "8ceb4b9ee5adedde47b31e975c1d90c73ad27b6b165a1dcd80c7c545eb65b903",
    "win32-x64.README": "a636a7183c58006351acbaf35303c0ed85c6e1320fd4e80de453ba6157de6311",
    "vips-dev-w64-all-8.18.0.zip": "c0f18eee6fd52bc8dc5c51dce484de5823ebaff018903d1fb9d030d2c24013a0",
}


def digest(path):
    result = hashlib.sha256()
    with path.open("rb") as src:
        for block in iter(lambda: src.read(1024 * 1024), b""):
            result.update(block)
    return result.hexdigest()


def download(base, name, cache, *, sha256=None, remote_name=None):
    expected = sha256 or HASHES[name]
    cache.mkdir(parents=True, exist_ok=True)
    path = cache / name
    if path.is_file() and digest(path) == expected:
        return path
    with tempfile.NamedTemporaryFile(dir=cache, delete=False) as tmp:
        partial = Path(tmp.name)
    try:
        subprocess.run(["curl", "-fsSL", "--retry", "3", "-o", partial, f"{base}/{remote_name or name}"], check=True)
        if digest(partial) != expected:
            raise ValueError(f"SHA-256 mismatch: {name}")
        partial.replace(path)
    finally:
        partial.unlink(missing_ok=True)
    return path


def stage_media(media, target, cache):
    binary = media / "bin"
    binary.mkdir(parents=True)
    for tool in ("ffmpeg", "ffprobe"):
        archive = download(FFMPEG, f"{tool}-{target}.gz", cache)
        dest = binary / (tool + (".exe" if target == "win32-x64" else ""))
        with gzip.open(archive, "rb") as src, dest.open("wb") as out:
            shutil.copyfileobj(src, out)
        dest.chmod(0o755)
    for suffix in ("LICENSE", "README"):
        shutil.copyfile(download(FFMPEG, f"{target}.{suffix}", cache), media / f"FFmpeg.{suffix}")

    if target == "win32-x64":
        vips_archive = download(VIPS, "vips-dev-w64-all-8.18.0.zip", cache)
        with ZipFile(vips_archive) as archive:
            for entry in archive.infolist():
                relative = Path(entry.filename).relative_to("vips-dev-8.18")
                if not relative.parts or relative.parts[0] not in {
                    "bin", "etc", "share", "LICENSE", "README.md", "versions.json",
                } or entry.is_dir():
                    continue
                dest = media / relative
                dest.parent.mkdir(parents=True, exist_ok=True)
                with archive.open(entry) as src, dest.open("wb") as out:
                    shutil.copyfileobj(src, out)
        return vips_archive
