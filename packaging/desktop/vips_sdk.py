"""Build the macOS libvips used by both govips and the packaged vips CLI."""

import json
import os
import shutil
import subprocess
from pathlib import Path

from media import VIPS_VERSION, vips_source


def build_macos_vips(work, media, cache, heif_lib, env):
    src = work / f"vips-{VIPS_VERSION}"
    build = work / "build-vips"
    prefix = work / "vips"
    subprocess.run(["tar", "-xf", vips_source(cache), "-C", work], check=True)
    # Meson and Go's cgo must agree on both the custom HEIF backend and libvips.
    dirs = [str(prefix / "lib/pkgconfig"), str(heif_lib / "pkgconfig")]
    if env.get("PKG_CONFIG_PATH"):
        dirs.append(env["PKG_CONFIG_PATH"])
    env = {**env, "PKG_CONFIG_PATH": os.pathsep.join(dirs)}
    # Opt in to codecs explicitly, so installing another Homebrew formula cannot
    # silently enable a GPL dependency. GIF input uses libvips' built-in nsgif.
    features = ("jpeg", "png", "webp", "tiff", "heif", "exif", "lcms", "zlib", "highway", "rsvg")
    subprocess.run([
        "meson", "setup", build, src, "--prefix", prefix, "--libdir", "lib", "--buildtype", "release",
        "--wrap-mode=nodownload", "-Ddefault_library=shared", "-Dauto_features=disabled",
        "-Dmodules=disabled", "-Dexamples=false", "-Dcplusplus=false",
        "-Dfftw=disabled", "-Dimagequant=disabled", "-Dpoppler=disabled",
        *(f"-D{name}=enabled" for name in features),
    ], env=env, check=True)
    jobs = env.get("CMAKE_BUILD_PARALLEL_LEVEL") or str(min(os.cpu_count() or 2, 6))
    subprocess.run(["meson", "compile", "-C", build, "-j", jobs], env=env, check=True)
    subprocess.run(["meson", "install", "-C", build, "--no-rebuild"], env=env, check=True)
    libdir = subprocess.check_output(["pkg-config", "--variable=libdir", "vips"], env=env, text=True)
    if Path(libdir.strip()).resolve() != (prefix / "lib").resolve():
        raise ValueError("pkg-config selected an external libvips")
    shutil.copy(src / "LICENSE", media / "libvips.LICENSE")
    return prefix, env


def link_macos_vips(env, prefix):
    # PKG_CONFIG_PATH alone doesn't invalidate Go's cached cgo packages. Put
    # this SDK before all other include/library paths and in cgo's cache key.
    return {**env,
            "CGO_CPPFLAGS": f'"-I{prefix / "include"}" ' + env.get("CGO_CPPFLAGS", ""),
            "CGO_LDFLAGS": f'"-L{prefix / "lib"}" ' + env.get("CGO_LDFLAGS", "")}


def check_macos_vips(binaries, prefix, heif_lib):
    lib = (prefix / "lib/libvips.dylib").resolve(strict=True)
    links = [(binary, lib) for binary in binaries]
    links.append((lib, heif_lib / "libheif.1.dylib"))
    for binary, dependency in links:
        paths = subprocess.check_output(["otool", "-L", binary], text=True)
        if f"\t{dependency} (" not in paths:
            raise ValueError(f"{binary} is not linked to the local {dependency}")


def check_image_libraries(media, frameworks=None):
    """Reject known unwanted image dependencies, including optional plugins."""
    blocked = ("libfftw", "libpoppler", "vips-poppler", "libx265", "libkvazaar")
    if frameworks is None:
        versions = json.loads((media / "versions.json").read_text(encoding="utf-8"))
        # This release uses the BSD-2-Clause fork of libimagequant 2.4.1.
        if (versions.get("vips") != VIPS_VERSION or versions.get("imagequant") != "2.4.1"
                or {"fftw", "poppler"} & versions.keys()):
            raise ValueError("Unexpected dependencies in the Windows libvips web build")
    else:
        blocked += ("libimagequant",)
    for root in (media, frameworks):
        if root is not None:
            for path in root.rglob("*"):
                if path.name.lower().startswith(blocked):
                    raise ValueError(f"Unexpected image dependency: {path}")
