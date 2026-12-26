"""Build libvips on Unix targets for both govips and the packaged vips CLI."""

import hashlib
import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

from media import VIPS_VERSION, vips_source
from opencv_sdk import compiler_identity

LINUX_SYSTEM_LIBS = (
    "linux-vdso.so", "linux-gate.so", "ld-linux",
    "libc.so.", "libm.so.", "libdl.so.", "librt.so.", "libpthread.so.",
    "libresolv.so.", "libutil.so.", "libnsl.so.", "libcrypt.so.",
    "libanl.so.", "libmvec.so.", "libnss_",
    "libgcc_s.so.", "libstdc++.so.",
)


def build_unix_vips(work, media, cache, heif_lib, env, target="macos"):
    cache.mkdir(parents=True, exist_ok=True)
    # Include resolved cache and heif_lib paths because Meson embeds the prefix into pkg-config and dylibs.
    fingerprint = hashlib.sha256(
        Path(__file__).read_bytes()
        + VIPS_VERSION.encode()
        + compiler_identity(env)
        + target.encode()
        + str(heif_lib.resolve()).encode()
        + str(cache.resolve()).encode()
    ).hexdigest()[:16]
    prefix = cache / f"vips-{VIPS_VERSION}-{target}-{fingerprint}"
    # Meson and Go's cgo must agree on both the custom HEIF backend and libvips.
    dirs = [str(prefix / "lib/pkgconfig"), str(heif_lib / "pkgconfig")]
    if env.get("PKG_CONFIG_PATH"):
        dirs.append(env["PKG_CONFIG_PATH"])
    env = {**env, "PKG_CONFIG_PATH": os.pathsep.join(dirs)}
    if not (prefix / ".complete").is_file():
        if prefix.exists():
            shutil.rmtree(prefix)
        with tempfile.TemporaryDirectory(dir=cache, prefix="vips-build-") as temporary:
            temp = Path(temporary)
            src = temp / f"vips-{VIPS_VERSION}"
            build = temp / "build-vips"
            subprocess.run(["tar", "-xf", vips_source(cache), "-C", temp], check=True)
            # Opt in to codecs explicitly, so installing another package cannot silently
            # enable a GPL dependency. GIF input uses libvips' built-in nsgif.
            # Older Linux baselines (Ubuntu 22.04 / Debian 12) ship libhwy < 1.0.5, so
            # disable highway there to keep the build reproducible across distros.
            features = ["jpeg", "png", "webp", "tiff", "heif", "exif", "lcms", "zlib", "rsvg"]
            disabled = ["fftw", "imagequant", "poppler"]
            if target == "macos":
                features.append("highway")
            else:
                disabled.append("highway")
            subprocess.run([
                "meson", "setup", build, src, "--prefix", prefix, "--libdir", "lib", "--buildtype", "release",
                "--wrap-mode=nodownload", "-Ddefault_library=shared", "-Dauto_features=disabled",
                "-Dmodules=disabled", "-Dexamples=false", "-Dcplusplus=false",
                *(f"-D{name}=disabled" for name in disabled),
                *(f"-D{name}=enabled" for name in features),
            ], env=env, check=True)
            jobs = env.get("CMAKE_BUILD_PARALLEL_LEVEL") or str(min(os.cpu_count() or 2, 6))
            subprocess.run(["meson", "compile", "-C", build, "-j", jobs], env=env, check=True)
            subprocess.run(["meson", "install", "-C", build, "--no-rebuild"], env=env, check=True)
            shutil.copy(src / "LICENSE", prefix / "libvips.LICENSE")
            (prefix / ".complete").write_text("ok\n", encoding="ascii")
    libdir = subprocess.check_output(["pkg-config", "--variable=libdir", "vips"], env=env, text=True)
    if Path(libdir.strip()).resolve() != (prefix / "lib").resolve():
        raise ValueError("pkg-config selected an external libvips")
    if media is not None:
        media.mkdir(parents=True, exist_ok=True)
        shutil.copy(prefix / "libvips.LICENSE", media / "libvips.LICENSE")
    return prefix, env


def build_macos_vips(work, media, cache, heif_lib, env):
    return build_unix_vips(work, media, cache, heif_lib, env, target="macos")


def link_unix_vips(env, prefix):
    # PKG_CONFIG_PATH alone doesn't invalidate Go's cached cgo packages. Put
    # this SDK before all other include/library paths and in cgo's cache key.
    return {**env,
            "CGO_CPPFLAGS": f'"-I{prefix / "include"}" ' + env.get("CGO_CPPFLAGS", ""),
            "CGO_LDFLAGS": f'"-L{prefix / "lib"}" ' + env.get("CGO_LDFLAGS", "")}


link_macos_vips = link_unix_vips


def check_macos_vips(binaries, prefix, heif_lib):
    lib = (prefix / "lib/libvips.dylib").resolve(strict=True)
    links = [(binary, lib) for binary in binaries]
    links.append((lib, heif_lib / "libheif.1.dylib"))
    for binary, dependency in links:
        paths = subprocess.check_output(["otool", "-L", binary], text=True)
        if f"\t{dependency} (" not in paths:
            raise ValueError(f"{binary} is not linked to the local {dependency}")


def _ldd_deps(binary, env):
    out = subprocess.check_output(["ldd", binary], env=env, text=True)
    deps = {}
    for line in out.splitlines():
        if "=>" not in line:
            continue
        left, right = line.split("=>", 1)
        soname = left.strip()
        target = right.strip()
        if target.startswith("not found"):
            raise FileNotFoundError(f"Unresolved shared library {soname} in {binary}")
        resolved = target.split(" (", 1)[0].strip()
        if resolved:
            deps[soname] = Path(resolved)
    return deps


def _is_linux_system_lib(soname):
    return soname.startswith(LINUX_SYSTEM_LIBS)


def check_linux_vips(binaries, prefix, heif_lib, extra_search=()):
    vips_lib = (prefix / "lib").resolve(strict=True)
    heif_dir = heif_lib.resolve(strict=True)
    search = [str(vips_lib), str(heif_dir), *(str(Path(p).resolve()) for p in extra_search)]
    env = {**os.environ, "LD_LIBRARY_PATH": os.pathsep.join(search)}
    libvips = next(vips_lib.glob("libvips.so.*"), None)
    libheif = next(heif_dir.glob("libheif.so.*"), None)
    if not libvips or not libheif:
        raise FileNotFoundError("Missing compiled libvips.so or libheif.so")
    for binary in binaries:
        deps = _ldd_deps(binary, env)
        vips_dep = next((path for name, path in deps.items() if name.startswith("libvips.so")), None)
        if not vips_dep or vips_dep.resolve().parent != vips_lib:
            raise ValueError(f"{binary} is not linked to the local libvips in {vips_lib}: {vips_dep}")
    vips_deps = _ldd_deps(libvips, env)
    heif_dep = next((path for name, path in vips_deps.items() if name.startswith("libheif.so")), None)
    if not heif_dep or heif_dep.resolve().parent != heif_dir:
        raise ValueError(f"{libvips} is not linked to the local libheif in {heif_dir}: {heif_dep}")
    heif_deps = _ldd_deps(libheif, env)
    de265_dep = next((path for name, path in heif_deps.items() if name.startswith("libde265.so")), None)
    if not de265_dep or de265_dep.resolve().parent != heif_dir:
        raise ValueError(f"{libheif} is not linked to the local libde265 in {heif_dir}: {de265_dep}")


def bundle_linux_libs(binaries, lib_dir, search_dirs):
    """Copy non-base shared libraries into lib_dir and rewrite ELF RUNPATHs."""
    lib_dir.mkdir(parents=True, exist_ok=True)
    search = [str(Path(p).resolve()) for p in search_dirs]
    env = {**os.environ, "LD_LIBRARY_PATH": os.pathsep.join(search)}
    pending = [Path(b) for b in binaries]
    bundled = {}
    while pending:
        current = pending.pop()
        for soname, resolved in _ldd_deps(current, env).items():
            if _is_linux_system_lib(soname) or soname in bundled:
                continue
            dest = lib_dir / soname
            shutil.copyfile(resolved.resolve(strict=True), dest)
            dest.chmod(0o755)
            bundled[soname] = dest
            pending.append(dest)
    for lib in bundled.values():
        subprocess.run(["patchelf", "--set-rpath", "$ORIGIN", lib], check=True)
    for binary in binaries:
        subprocess.run(["patchelf", "--set-rpath", "$ORIGIN/lib", binary], check=True)
    # Verify every binary and bundled .so resolves without LD_LIBRARY_PATH.
    clean_env = {k: v for k, v in os.environ.items() if k != "LD_LIBRARY_PATH"}
    lib_root = lib_dir.resolve(strict=True)
    for item in [*binaries, *bundled.values()]:
        for soname, resolved in _ldd_deps(item, clean_env).items():
            if _is_linux_system_lib(soname):
                continue
            if resolved.resolve().parent != lib_root:
                raise ValueError(f"{item} resolved {soname} outside {lib_root}: {resolved}")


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
