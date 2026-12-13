"""Build libvips' HEIF backend with HEVC decoding and AV1 support on both platforms."""

import shutil
import subprocess
from zipfile import ZipFile

from media import VIPS_DIR, download
from opencv_sdk import cmake_install

# Match libheif, libaom and libwebp to versions.json in the pinned libvips distribution.
HEIF_VERSION = "1.20.2"
DE265_VERSION = "1.1.3"
HEIF = f"libheif-{HEIF_VERSION}"
DE265 = f"libde265-{DE265_VERSION}"
AOM = "libaom-3.13.1"
WEBP = "libwebp-1.6.0"
SOURCES = {
    HEIF: (f"https://github.com/strukturag/libheif/releases/download/v{HEIF_VERSION}",
                       "68ac9084243004e0ef3633f184eeae85d615fe7e4444373a0a21cebccae9d12a"),
    DE265: (f"https://github.com/strukturag/libde265/releases/download/v{DE265_VERSION}",
                       "554228bd17788c99a7e63b37ab5634722190e6e2bf60c1dcb01cef328e133905"),
    AOM: ("https://storage.googleapis.com/aom-releases",
                      "19e45a5a7192d690565229983dad900e76b513a02306c12053fb9a262cbeca7d"),
    WEBP: ("https://storage.googleapis.com/downloads.webmproject.org/releases/webp",
                      "e4ab7009bf0629fd11982d4c2aa83964cf244cffba7347ecd39019a9e38c4564"),
}


def source_archives(cache, target):
    for name, (base, sha) in SOURCES.items():
        if target == "macos" and name in (AOM, WEBP):
            continue  # Use the same dependencies as Homebrew libvips.
        yield download(base, name + ".tar.gz", cache, sha256=sha)


def stage_heif(work, media, cache, env, vips_archive=None):
    target = "windows" if vips_archive else "macos"
    work.mkdir()
    for archive in source_archives(cache, target):
        subprocess.run(["tar", "-xzf", archive, "-C", work], check=True)
    install = work / "install"
    shared = ["-DBUILD_SHARED_LIBS=ON"]
    if target == "macos":
        shared.extend([f"-DCMAKE_INSTALL_NAME_DIR={install / 'lib'}",
                       "-DCMAKE_SHARED_LINKER_FLAGS=-Wl,-headerpad_max_install_names"])
    # ENABLE_DECODER controls the standalone dec265 tool. The library always includes the decoder.
    cmake_install(work / DE265, work / "build-de265", install, target, env,
                  [*shared, "-DENABLE_DECODER=OFF", "-DENABLE_ENCODER=OFF", "-DENABLE_SDL=OFF"])
    de265 = "libde265.dll.a" if vips_archive else "libde265.dylib"
    options = [
        *shared, "-DBUILD_TESTING=OFF", "-DWITH_EXAMPLES=OFF", "-DWITH_GDK_PIXBUF=OFF",
        "-DENABLE_PLUGIN_LOADING=OFF", "-DWITH_LIBDE265=ON", "-DWITH_X265=OFF",
        "-DWITH_KVAZAAR=OFF", "-DWITH_OpenH264_DECODER=OFF",
        "-DLIBDE265_INCLUDE_DIR=" + (install / "include").as_posix(),
        "-DLIBDE265_LIBRARY=" + (install / "lib" / de265).as_posix(),
    ]
    if vips_archive:
        with ZipFile(vips_archive) as archive:
            for name in ("libaom.lib", "libsharpyuv.lib"):
                (work / name).write_bytes(archive.read(f"{VIPS_DIR}/lib/{name}"))
        options.extend([
            "-DAOM_INCLUDE_DIR=" + (work / AOM).as_posix(),
            "-DAOM_LIBRARY=" + (work / "libaom.lib").as_posix(),
            "-DLIBSHARPYUV_INCLUDE_DIR=" + (work / WEBP).as_posix(),
            "-DLIBSHARPYUV_LIBRARY=" + (work / "libsharpyuv.lib").as_posix(),
        ])
    cmake_install(work / HEIF, work / "build-heif", install, target, env, options)
    if vips_archive:
        for name in ("libheif.dll", "libde265.dll"):
            shutil.copyfile(install / "bin" / name, media / "bin" / name)
    for name in (HEIF, DE265):
        dest = media / "licenses" / name
        dest.mkdir(parents=True)
        shutil.copy(work / name / "COPYING", dest)
    return install / "lib"
