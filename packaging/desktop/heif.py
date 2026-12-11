"""Build Windows libvips' HEIF dependency with HEVC decoding and its original AV1 codecs."""

import shutil
import subprocess
from zipfile import ZipFile

from media import download
from opencv_sdk import cmake_install

# Match libheif, libaom and libwebp to versions.json in the pinned libvips distribution.
SOURCES = {
    "libheif-1.20.2": ("https://github.com/strukturag/libheif/releases/download/v1.20.2",
                       "68ac9084243004e0ef3633f184eeae85d615fe7e4444373a0a21cebccae9d12a"),
    "libde265-1.1.3": ("https://github.com/strukturag/libde265/releases/download/v1.1.3",
                       "554228bd17788c99a7e63b37ab5634722190e6e2bf60c1dcb01cef328e133905"),
    "libaom-3.13.1": ("https://storage.googleapis.com/aom-releases",
                      "19e45a5a7192d690565229983dad900e76b513a02306c12053fb9a262cbeca7d"),
    "libwebp-1.6.0": ("https://storage.googleapis.com/downloads.webmproject.org/releases/webp",
                      "e4ab7009bf0629fd11982d4c2aa83964cf244cffba7347ecd39019a9e38c4564"),
}


def stage_heif(work, media, cache, env, vips_archive):
    work.mkdir()
    for name, (base, sha) in SOURCES.items():
        archive = download(base, name + ".tar.gz", cache, sha256=sha)
        subprocess.run(["tar", "-xzf", archive, "-C", work], check=True)
    install = work / "install"
    with ZipFile(vips_archive) as archive:
        for name in ("libaom.lib", "libsharpyuv.lib"):
            (work / name).write_bytes(archive.read("vips-dev-8.18/lib/" + name))
    # ENABLE_DECODER controls the standalone dec265 tool. The library always includes the decoder.
    cmake_install(work / "libde265-1.1.3", work / "build-de265", install, "windows", env,
                  ["-DBUILD_SHARED_LIBS=ON", "-DENABLE_DECODER=OFF"])
    options = [
        "-DBUILD_SHARED_LIBS=ON", "-DBUILD_TESTING=OFF", "-DWITH_EXAMPLES=OFF", "-DWITH_GDK_PIXBUF=OFF",
        "-DENABLE_PLUGIN_LOADING=OFF", "-DWITH_X265=OFF", "-DWITH_OpenH264_DECODER=OFF",
        "-DLIBDE265_INCLUDE_DIR=" + (install / "include").as_posix(),
        "-DLIBDE265_LIBRARY=" + (install / "lib/libde265.dll.a").as_posix(),
        "-DAOM_INCLUDE_DIR=" + (work / "libaom-3.13.1").as_posix(),
        "-DAOM_LIBRARY=" + (work / "libaom.lib").as_posix(),
        "-DLIBSHARPYUV_INCLUDE_DIR=" + (work / "libwebp-1.6.0").as_posix(),
        "-DLIBSHARPYUV_LIBRARY=" + (work / "libsharpyuv.lib").as_posix(),
    ]
    cmake_install(work / "libheif-1.20.2", work / "build-heif", install, "windows", env, options)
    for name in ("libheif.dll", "libde265.dll"):
        shutil.copyfile(install / "bin" / name, media / "bin" / name)
    for name in ("libheif-1.20.2", "libde265-1.1.3"):
        dest = media / "licenses" / name
        dest.mkdir(parents=True)
        shutil.copy(work / name / "COPYING", dest)
