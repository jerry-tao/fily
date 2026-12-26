"""Build a standalone LGPL/CDDL LibRaw dcraw_emu CLI fallback without GPL demosaic packs."""

import hashlib
import re
import shutil
import subprocess
import tempfile
from pathlib import Path

from media import download
from opencv_sdk import cmake_install, compiler_identity

LIBRAW_VERSION = "0.22.3"
LIBRAW_ARCHIVE = f"LibRaw-{LIBRAW_VERSION}.tar.gz"
LIBRAW_SHA256 = "7edf96c5b70cff88980a02ab0fc8af125cb6a4a377985573c654439d9d02355c"
LICENSE_FILES = ("LICENSE.LGPL", "LICENSE.CDDL", "COPYRIGHT")


def libraw_source(cache):
    return download(
        "https://github.com/LibRaw/LibRaw/archive/refs/tags",
        LIBRAW_ARCHIVE,
        cache,
        sha256=LIBRAW_SHA256,
        remote_name=f"{LIBRAW_VERSION}.tar.gz",
    )


def _libraw_sources(makefile_am):
    text = makefile_am.read_text(encoding="utf-8")
    match = re.search(r"lib_libraw_a_SOURCES\s*=\s*(.*?)(?:\n\s*\n|\n\w+\s*=)", text, re.S)
    if not match:
        raise ValueError("Failed to locate lib_libraw_a_SOURCES in Makefile.am")
    block = match.group(1).replace("\\\n", " ")
    sources = [item.strip() for item in block.split() if item.strip().endswith(".cpp")]
    if not sources:
        raise ValueError("No LibRaw sources parsed from Makefile.am")
    return sources


def build_libraw_sdk(cache, target, env):
    cache.mkdir(parents=True, exist_ok=True)
    fingerprint = hashlib.sha256(
        Path(__file__).read_bytes() + LIBRAW_SHA256.encode() + compiler_identity(env)
    ).hexdigest()[:16]
    sdk = cache / f"libraw-{LIBRAW_VERSION}-{target}-{fingerprint}"
    if (sdk / ".complete").is_file():
        return sdk
    if sdk.exists():
        shutil.rmtree(sdk)
    archive = libraw_source(cache)
    with tempfile.TemporaryDirectory(dir=cache, prefix="libraw-build-") as temporary:
        work = Path(temporary)
        subprocess.run(["tar", "-xzf", archive, "-C", work], check=True)
        src = work / f"LibRaw-{LIBRAW_VERSION}"
        sources = _libraw_sources(src / "Makefile.am")
        source_lines = "\n  ".join(sources)
        (src / "CMakeLists.txt").write_text(
            "cmake_minimum_required(VERSION 3.16)\n"
            "project(libraw_cli LANGUAGES C CXX)\n"
            "set(CMAKE_CXX_STANDARD 14)\n"
            "add_library(raw STATIC\n"
            f"  {source_lines}\n"
            ")\n"
            "target_include_directories(raw PUBLIC ${CMAKE_CURRENT_SOURCE_DIR})\n"
            "target_compile_definitions(raw PUBLIC LIBRAW_NOTHREADS)\n"
            "target_compile_options(raw PRIVATE -w)\n"
            "add_executable(dcraw_emu samples/dcraw_emu.cpp)\n"
            "target_link_libraries(dcraw_emu PRIVATE raw)\n"
            "target_compile_options(dcraw_emu PRIVATE -w)\n"
            "if(WIN32)\n"
            "  target_link_libraries(dcraw_emu PRIVATE ws2_32)\n"
            "  target_link_options(dcraw_emu PRIVATE -static -static-libgcc -static-libstdc++)\n"
            "endif()\n"
            "install(TARGETS dcraw_emu RUNTIME DESTINATION bin)\n",
            encoding="utf-8",
        )
        install = work / "install"
        cmake_install(src, work / "build", install, target, env, [])
        licenses = install / "licenses"
        licenses.mkdir(parents=True, exist_ok=True)
        for name in LICENSE_FILES:
            shutil.copyfile(src / name, licenses / name)
        (install / ".complete").write_text("ok\n", encoding="ascii")
        try:
            install.rename(sdk)
        except OSError:
            if not (sdk / ".complete").is_file():
                raise
    return sdk


def stage_libraw(work, media, cache, env, target):
    sdk = build_libraw_sdk(cache, target, env)
    exe = "dcraw_emu.exe" if target == "windows" else "dcraw_emu"
    binary_dir = media / "bin"
    binary_dir.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(sdk / "bin" / exe, binary_dir / exe)
    if target != "windows":
        (binary_dir / exe).chmod(0o755)
    licenses = media / "licenses" / "LibRaw"
    licenses.mkdir(parents=True, exist_ok=True)
    for name in LICENSE_FILES:
        shutil.copyfile(sdk / "licenses" / name, licenses / name)
    return binary_dir / exe
