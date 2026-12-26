"""Build the pinned CPU-only OpenCV SDK with the same C++ compiler used by CGO."""

import hashlib
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

from media import download

VERSION = "4.10.0"
WINDOWS_WORLD = "opencv_world" + VERSION.replace(".", "")
ARCHIVE = f"opencv-{VERSION}.tar.gz"
SOURCE_SHA = "b2171af5be6b26f7a06b1229948bbb2bdaa74fcf5cd097e0af6378fce50a6eb9"
CONFIG = Path(__file__).with_name("opencv.cmake")


def cmake_install(src, build, install, target, env, options):
    configure = ["cmake", "-S", src, "-B", build, "-G", "Ninja", *options,
                 "-DCMAKE_BUILD_TYPE=Release", f"-DCMAKE_INSTALL_PREFIX={install.as_posix()}",
                 "-DCMAKE_C_COMPILER=" + env["CC"], "-DCMAKE_CXX_COMPILER=" + env["CXX"]]
    if target == "windows" and os.name != "nt":
        configure.extend(["-DCMAKE_SYSTEM_NAME=Windows", "-DCMAKE_SYSTEM_PROCESSOR=AMD64",
                          "-DCMAKE_RC_COMPILER=" + env["WINDRES"],
                          "-DCMAKE_FIND_ROOT_PATH_MODE_LIBRARY=ONLY", "-DCMAKE_FIND_ROOT_PATH_MODE_INCLUDE=ONLY",
                          "-DCMAKE_FIND_ROOT_PATH_MODE_PACKAGE=ONLY", "-DCMAKE_DISABLE_FIND_PACKAGE_PkgConfig=ON"])
    subprocess.run(configure, env=env, check=True)
    jobs = env.get("CMAKE_BUILD_PARALLEL_LEVEL") or str(min(os.cpu_count() or 2, 6))
    subprocess.run(["cmake", "--build", build, "--parallel", jobs], env=env, check=True)
    subprocess.run(["cmake", "--install", build, "--strip"], env=env, check=True)


def compiler_identity(env):
    cxx = env["CXX"]
    return subprocess.check_output([cxx, "--version"]) + subprocess.check_output([cxx, "-dumpmachine"])


def build_sdk(cache, target, env):
    identity = compiler_identity(env)
    fingerprint = hashlib.sha256(CONFIG.read_bytes() + SOURCE_SHA.encode() + identity).hexdigest()[:16]
    sdk = cache / f"opencv-{VERSION}-{target}-{fingerprint}"
    if sdk.is_dir():
        return sdk
    archive = download("https://github.com/opencv/opencv/archive/refs/tags", ARCHIVE, cache,
                       sha256=SOURCE_SHA, remote_name=f"{VERSION}.tar.gz")
    # Publish only a complete SDK. Concurrent builds can independently finish in either order.
    with tempfile.TemporaryDirectory(dir=cache, prefix="opencv-build-") as temporary:
        work = Path(temporary)
        src = work / f"opencv-{VERSION}"
        build = work / "build"
        install = work / "install"
        subprocess.run(["tar", "-xzf", archive, "-C", work], check=True)
        cmake_install(src, build, install, target, env, ["-C", CONFIG])
        shutil.copyfile(src / "LICENSE", install / "OpenCV.LICENSE")
        try:
            install.rename(sdk)
        except OSError:
            if not sdk.is_dir():
                raise
    return sdk


def compiler_env(target):
    env = {**os.environ, "CGO_ENABLED": "1"}
    if target == "windows":
        prefix = "" if os.name == "nt" else "x86_64-w64-mingw32-"
        env.update(GOOS="windows", GOARCH="amd64")
        env.setdefault("CC", prefix + "gcc")
        env.setdefault("CXX", prefix + "g++")
        env.setdefault("WINDRES", prefix + "windres")
    elif target == "linux":
        env.setdefault("CC", "gcc")
        env.setdefault("CXX", "g++")
    else:
        env.setdefault("CC", "clang")
        env.setdefault("CXX", "clang++")
    return env


def link_sdk(env, sdk, target):
    # customenv selects these flags instead of GoCV's hardcoded C:/opencv paths.
    include = (sdk / "include/opencv4").as_posix()
    lib = (sdk / "lib").as_posix()
    name = WINDOWS_WORLD if target == "windows" else "opencv_world"
    return {**env, "CGO_CPPFLAGS": f'"-I{include}"', "CGO_CXXFLAGS": "-O2 -std=c++17",
            "CGO_LDFLAGS": f'"-L{lib}" -l{name}'}


def stage_licenses(sdk, media):
    notices = media / "licenses/opencv"
    shutil.copytree(sdk / "share/licenses/opencv4", notices)
    shutil.copyfile(sdk / "OpenCV.LICENSE", notices / "OpenCV.LICENSE")


def stage_windows_runtime(payload, sdk, env):
    """Put the OpenCV DLL and its MinGW runtime dependencies beside the GUI executable."""
    world, = (sdk / "bin").glob(f"*{WINDOWS_WORLD}.dll")
    shutil.copy(world, payload)
    cxx = env["CXX"]
    objdump = subprocess.check_output([cxx, "-print-prog-name=objdump"], text=True).strip()
    stdlib = Path(subprocess.check_output([cxx, "-print-file-name=libstdc++-6.dll"], text=True).strip())
    search = [Path(shutil.which(cxx)).parent, stdlib.parent, stdlib.parent.parent / "bin"]
    pending = [payload / "Fily.exe", payload / world.name]
    while pending:
        imports = subprocess.check_output([objdump, "-p", pending.pop()], text=True, errors="replace")
        for line in imports.splitlines():
            if "DLL Name:" not in line:
                continue
            name = line.split("DLL Name:", 1)[1].strip()
            if not name.lower().startswith("lib") or (payload / name).is_file():
                continue
            dll = next((folder / name for folder in search if (folder / name).is_file()), None)
            if not dll:
                raise FileNotFoundError(f"Missing MinGW runtime {name} for {cxx}")
            shutil.copyfile(dll, payload / name)
            pending.append(payload / name)
    return world.name
