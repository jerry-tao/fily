"""Stage the upstream media tools for an offline installation."""

import hashlib
import mmap
import shutil
import subprocess
import tarfile
import tempfile
from pathlib import Path
from zipfile import ZipFile

JELLYFIN = "https://github.com/jellyfin/jellyfin-ffmpeg"
VERSION = "8.1.3-2"
RELEASE = f"{JELLYFIN}/releases/download/v{VERSION}"
SOURCE = f"jellyfin-ffmpeg-{VERSION}.tar.gz"
SOURCE_URL = f"{JELLYFIN}/archive/refs/tags/v{VERSION}.tar.gz"
PACKAGES = {
    "darwin-arm64": f"jellyfin-ffmpeg_{VERSION}_portable_macarm64-gpl.tar.xz",
    "darwin-x64": f"jellyfin-ffmpeg_{VERSION}_portable_mac64-gpl.tar.xz",
    "linux-arm64": f"jellyfin-ffmpeg_{VERSION}_portable_linuxarm64-gpl.tar.xz",
    "linux-x64": f"jellyfin-ffmpeg_{VERSION}_portable_linux64-gpl.tar.xz",
    "win32-x64": f"jellyfin-ffmpeg_{VERSION}_portable_win64-clang-gpl.zip",
}
VIPS_VERSION = "8.18.0"
VIPS_DIR = "vips-dev-" + VIPS_VERSION.rsplit(".", 1)[0]
VIPS_SOURCE = f"vips-{VIPS_VERSION}.tar.xz"
VIPS_WINDOWS = f"vips-dev-w64-web-{VIPS_VERSION}.zip"
HASHES = {
    SOURCE: "f8fefe98e57cb02b884bc67b843712071b7c652822b86786fd64da7e015e4078",
    PACKAGES["darwin-arm64"]: "d898cc819e7c4e9219d6410ddbdaada0838f14bec6ff89e283639915394cb43f",
    PACKAGES["darwin-x64"]: "d394180f1155f84857544a48a99869f5741ccc50c5a1f73d2797429a2b326448",
    PACKAGES["linux-arm64"]: "6522585818059cc886363fb1dee86ac9b8579fec3b914337fb92974ef9eb9884",
    PACKAGES["linux-x64"]: "1df84d04c4322902dba81c290508cdf3d89524d210b9fe03154bea6c4e3bfbb6",
    PACKAGES["win32-x64"]: "b65dd5011a80b5abec08bd559489cf188217238c8e38b5bf553504c974f5694d",
    VIPS_SOURCE: "b85ab92280c30d22f5c8fe2f68b809cddb7eaac437d8c33474475dac84ddc574",
    VIPS_WINDOWS: "11c65f05ee371a4f610f551609c48cb402d9188f74b9084a6562e624fce43577",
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


def unpack_tools(archive, binary):
    # The portable releases contain two standalone binaries at the archive root.
    if archive.suffix == ".zip":
        with ZipFile(archive) as z:
            for name in ("ffmpeg.exe", "ffprobe.exe"):
                with z.open(name) as src, (binary / name).open("wb") as out:
                    shutil.copyfileobj(src, out)
        return
    pending = {"ffmpeg", "ffprobe"}
    with tarfile.open(archive, "r|xz") as tar:
        for entry in tar:
            name = Path(entry.name).name
            if name in pending and entry.isfile():
                dest = binary / name
                with tar.extractfile(entry) as src, dest.open("wb") as out:
                    shutil.copyfileobj(src, out)
                dest.chmod(0o755)
                pending.remove(name)
    if pending:
        raise ValueError(f"Missing {sorted(pending)} in {archive.name}")


def tool_configuration(path):
    # Also check cross builds where we cannot execute the target's tools.
    with path.open("rb") as f, mmap.mmap(f.fileno(), 0, access=mmap.ACCESS_READ) as binary:
        marker = binary.find(b"--extra-version=Jellyfin")
        if marker < 0 or binary.find(b"--enable-nonfree") >= 0:
            raise ValueError(f"Unexpected or nonfree FFmpeg build: {path}")
        start = binary.rfind(b"\0", 0, marker) + 1
        end = binary.find(b"\0", marker)
        config = binary[start:end].decode("ascii")
        if not {"--enable-gpl", "--enable-version3", "--enable-libx264"} <= set(config.split()):
            raise ValueError(f"Missing FFmpeg build options: {path}")
        return config


def stage_ffmpeg(media, target, cache):
    name = PACKAGES[target]
    archive = download(RELEASE, name, cache)
    source = download(f"{JELLYFIN}/archive/refs/tags", SOURCE, cache, remote_name=f"v{VERSION}.tar.gz")
    binary = media / "bin"
    binary.mkdir(parents=True, exist_ok=True)
    unpack_tools(archive, binary)
    ext = ".exe" if target == "win32-x64" else ""
    config = tool_configuration(binary / ("ffmpeg" + ext))
    if config != tool_configuration(binary / ("ffprobe" + ext)):
        raise ValueError("Mismatched FFmpeg and FFprobe builds")
    # Portable archives omit license files. Use the same revision as the executables.
    with tarfile.open(source, "r:gz") as tar:
        for src, dest in (("COPYING.GPLv3", "FFmpeg.LICENSE"), ("LICENSE.md", "FFmpeg.LICENSE.md")):
            with tar.extractfile(f"jellyfin-ffmpeg-{VERSION}/{src}") as f:
                (media / dest).write_bytes(f.read())
    (media / "FFmpeg.README").write_text(
        f"Jellyfin FFmpeg {VERSION} (ffmpeg and ffprobe)\n"
        "Copyright the FFmpeg developers and Jellyfin contributors.\n"
        "GNU GPL version 3 or later. See FFmpeg.LICENSE and FFmpeg.LICENSE.md.\n"
        "Fily launches these standalone tools as separate processes. macOS copies are re-signed.\n\n"
        f"Upstream package: {RELEASE}/{name}\nSHA-256: {HASHES[name]}\n"
        f"Source: {SOURCE_URL}\nSHA-256: {HASHES[SOURCE]}\n"
        f"Build scripts: {JELLYFIN}/tree/v{VERSION}/builder\n"
        "See the accompanying *-media-sources.zip for the source archive.\n\n"
        f"Upstream build configuration:\n{config}\n",
        encoding="utf-8")


def vips_source(cache):
    return download(f"https://github.com/libvips/libvips/releases/download/v{VIPS_VERSION}", VIPS_SOURCE, cache)


def stage_windows_vips(media, cache):
    vips_archive = download(f"https://github.com/libvips/build-win64-mxe/releases/download/v{VIPS_VERSION}",
                            VIPS_WINDOWS, cache)
    with ZipFile(vips_archive) as archive:
        for entry in archive.infolist():
            relative = Path(entry.filename).relative_to(VIPS_DIR)
            if not relative.parts or relative.parts[0] not in {
                "bin", "etc", "share", "LICENSE", "README.md", "versions.json",
            } or entry.is_dir():
                continue
            dest = media / relative
            dest.parent.mkdir(parents=True, exist_ok=True)
            with archive.open(entry) as src, dest.open("xb") as out:
                shutil.copyfileobj(src, out)
    return vips_archive
