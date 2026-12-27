"""Build an offline Fily installer from the current checkout."""

import argparse
import base64
import os
import platform
import plistlib
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path
from zipfile import ZipFile

from heif import build_heif_sdk, source_archives, stage_heif
from libraw import build_libraw_sdk, libraw_source, stage_libraw
from media import SOURCE, VIPS_VERSION, VIPS_WINDOWS, digest, stage_ffmpeg, stage_windows_vips, vips_source
from opencv_sdk import build_sdk, compiler_env, link_sdk, stage_licenses, stage_windows_runtime
from verify_face import verify_worker
from verify_media import verify_media
from vips_sdk import (
    build_macos_vips,
    build_unix_vips,
    bundle_linux_libs,
    check_image_libraries,
    check_linux_vips,
    check_macos_vips,
    link_macos_vips,
    link_unix_vips,
)

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
BUILD = ROOT / "build"
CACHE = BUILD / "desktop-cache"


TMDB_BUILTIN_MASK = b"fily-tmdb-builtin-v1"


def encode_builtin_tmdb_key(raw):
    data = raw.encode("utf-8")
    masked = bytes(b ^ TMDB_BUILTIN_MASK[i % len(TMDB_BUILTIN_MASK)] for i, b in enumerate(data))
    return base64.b64encode(masked).decode("ascii")


def run(*args, cwd=ROOT, env=None):
    try:
        subprocess.run(args, cwd=cwd, env=env, check=True)
    except subprocess.CalledProcessError as exc:
        redacted = [
            re.sub(r"(builtinAPIKey(?:Encoded)?=)[^\s]+", r"\1<redacted>", str(a))
            for a in args
        ]
        raise subprocess.CalledProcessError(exc.returncode, redacted, exc.output, exc.stderr) from None


def build_version(base, commit, dev_run):
    if not dev_run:
        return base
    if not re.fullmatch(r"[1-9][0-9]*", dev_run):
        raise ValueError("FILY_DEV_RUN must be a positive workflow run number")
    return f"{base}-dev.{dev_run}+{commit[:8]}"


def installer_prefix(version, commit):
    # The development version already ends in the short commit.
    return f"Fily-{version}" if "+" in version else f"Fily-{version}-{commit[:8]}"


def linker_flags(version, commit):
    pkg = "github.com/jerry-tao/fily/pkg"
    flags = f"-ldflags=-s -w -X {pkg}.Commit={commit} -X {pkg}.buildVersion={version}"
    tmdb_key = os.environ.get("FILY_TMDB_API_KEY", "").strip()
    if tmdb_key:
        encoded = encode_builtin_tmdb_key(tmdb_key)
        flags += f" -X {pkg}/scraper/tmdb.builtinAPIKeyEncoded={encoded}"
    return flags


def web_export(work, commit, version, desktop=True):
    web = work / "web"
    web.mkdir()
    for name in ("package.json", "package-lock.json", "next.config.ts", "tsconfig.json"):
        shutil.copy(ROOT / "web" / name, web)
    for name in ("src", "public"):
        source = ROOT / "web" / name
        if source.exists():
            shutil.copytree(source, web / name)
    npm = shutil.which("npm.cmd" if os.name == "nt" else "npm")
    if not npm:
        sys.exit("Install Node.js and npm first.")
    run(npm, "ci", "--no-audit", "--no-fund", cwd=web)
    mode = "FILY_DESKTOP_EXPORT" if desktop else "FILY_STATIC_EXPORT"
    run(npm, "run", "build", cwd=web,
        env={**os.environ, mode: "1", "FILY_BUILD_COMMIT": commit,
             "FILY_BUILD_VERSION": version})
    return web / "out"


def stage_notices(media, env, package="./cmd/desktop"):
    for name in ("LICENSE", "NOTICE"):
        shutil.copyfile(ROOT / name, media.parent / name)
    notices = media / "licenses"
    notices.mkdir(parents=True, exist_ok=True)
    for name in ("LICENSE-yunet", "LICENSE-sface"):
        shutil.copyfile(ROOT / "pkg/face/models" / name, notices / name)
    # Collect licenses of Go modules actually used by this platform and build.
    fmt = "{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}\t{{.Dir}}{{end}}{{end}}"
    modules = subprocess.check_output(["go", "list", "-buildvcs=false", "-deps", "-tags=faceopencv,customenv",
                                       "-f", fmt, package], cwd=ROOT, env=env, text=True)
    goroot = subprocess.check_output(["go", "env", "GOROOT"], cwd=ROOT, env=env, text=True).strip()
    with (notices / "Go.txt").open("wb") as out:
        out.write((Path(goroot) / "LICENSE").read_bytes())
        for entry in sorted(set(modules.splitlines())):
            if not entry:
                continue
            module, directory = entry.split("\t")
            for file in sorted(Path(directory).iterdir()):
                if file.is_file() and file.name.lower().startswith(("license", "copying", "notice")):
                    out.write(f"\n\n{module} — {file.name}\n\n".encode())
                    out.write(file.read_bytes())


def test_native(env):
    run("go", "test", "./cmd/...", env=env)
    # Exercise desktop restarts, native file watching, in-progress copies and backup retries.
    run("go", "test", "./pkg/http", "./pkg/fily", "./pkg/fs", "./pkg/synced", "-run",
        "TestDesktop|TestWatch|TestIndexDefersActiveCopy|"
        "TestBackupKeepsPreviousVersionDuringCopy|TestScheduledBackupRetriesBusyFile|"
        "TestIndexEventRevalidatesCachedChecksum|TestPausedWindowsWriter", env=env)


def verify_app(binary, version, commit):
    actual = subprocess.check_output([binary, "--version"], text=True, timeout=30).strip()
    if actual != f"Version: {version} Commit: {commit}":
        raise ValueError(f"Unexpected desktop build: {actual}")
    verify_media(binary)
    verify_worker(binary)


def macos(work, dist, version, commit, test):
    arch = {"arm64": "arm64", "x86_64": "x64"}[platform.machine()]
    image = work / "image"
    app = image / "Fily.app"
    contents = app / "Contents"
    resources = contents / "Resources"
    mac = contents / "MacOS"
    mac.mkdir(parents=True)
    shutil.copytree(dist, resources / "dist")
    shutil.copy(HERE / "Fily.icns", resources)
    # Keep Apple's numeric bundle fields separate from the full dev version.
    numeric_version = version.split("-", 1)[0]
    info = {"CFBundleIdentifier": "com.jerrytao.fily", "CFBundleName": "Fily",
            "CFBundleExecutable": "Fily", "CFBundleIconFile": "Fily.icns", "CFBundlePackageType": "APPL",
            "CFBundleVersion": numeric_version, "CFBundleShortVersionString": numeric_version, "LSUIElement": True}
    (contents / "Info.plist").write_bytes(plistlib.dumps(info))
    media = resources / "media"
    stage_ffmpeg(media, f"darwin-{arch}", CACHE)
    env = compiler_env("macos")
    heif_lib = stage_heif(work / "heif", media, CACHE, env)
    stage_libraw(work / "libraw", media, CACHE, env, "macos")
    vips, env = build_macos_vips(work, media, CACHE, heif_lib, env)
    sdk = build_sdk(CACHE, "macos", env)
    if test:
        # Run before the temporary SDK is removed, using the same libvips as Fily.
        test_native(link_macos_vips(env, vips))
    stage_licenses(sdk, media)
    stage_notices(media, env)
    run("go", "build", "-buildvcs=false", "-tags=faceopencv,customenv", "-trimpath",
        linker_flags(version, commit) + " -extldflags=-Wl,-headerpad_max_install_names",
        "-o", mac / "Fily", "./cmd/desktop", env=link_macos_vips(link_sdk(env, sdk, "macos"), vips))
    # The face worker uses the vips CLI for formats outside OpenCV's codecs, including HEIC.
    shutil.copyfile(vips / "bin/vips", mac / "vips")
    (mac / "vips").chmod(0o755)
    binaries = [mac / "Fily", mac / "vips"]
    check_macos_vips(binaries, vips, heif_lib)
    fix = [arg for binary in binaries for arg in ("-x", binary)]
    frameworks = contents / "Frameworks"
    inner = "@executable_path/../Frameworks/"
    run("dylibbundler", "-b", "-ns", "-cd", "-d", frameworks, "-p", inner, "-s", sdk / "lib", *fix)
    for name in ("libheif.1.dylib", "libde265.0.dylib"):
        if not (frameworks / (heif_lib / name).resolve().name).is_file():
            raise ValueError(f"libvips did not pick up the packaged {name}.")
    check_image_libraries(media, frameworks)
    for binary in [*frameworks.glob("*.dylib"), *binaries]:
        # dylibbundler maps every original LC_RPATH to the same directory.
        # Recent dyld rejects Mach-O files containing multiple identical entries.
        commands = subprocess.check_output(["otool", "-l", binary], text=True)
        count = commands.count(f"path {inner} (offset ")
        for _ in range(count - 1):
            run("install_name_tool", "-delete_rpath", inner, binary)
        if binary != mac / "Fily":
            run("codesign", "--force", "--sign", "-", binary)
    for binary in (media / "bin").iterdir():
        run("codesign", "--force", "--sign", "-", binary)
    run("codesign", "--force", "--sign", "-", app)
    run("codesign", "--verify", "--deep", "--strict", app)
    verify_app(mac / "Fily", version, commit)
    (image / "Applications").symlink_to("/Applications")
    name = f"{installer_prefix(version, commit)}-macOS-{arch}.dmg"
    run("hdiutil", "create", "-quiet", "-volname", "Fily", "-format", "UDZO", "-srcfolder", image, work / name)
    return work / name, media


def windows(work, dist, version, commit, test):
    payload = work / "payload"
    shutil.copytree(dist, payload / "dist")
    icon = ROOT / "cmd" / "desktop" / "icon.ico"
    shutil.copy(icon, payload / "Fily.ico")
    media = payload / "media"
    stage_ffmpeg(media, "win32-x64", CACHE)
    vips_archive = stage_windows_vips(media, CACHE)
    env = compiler_env("windows")
    stage_heif(work / "heif", media, CACHE, env, vips_archive)
    stage_libraw(work / "libraw", media, CACHE, env, "windows")
    check_image_libraries(media)
    sdk = build_sdk(CACHE, "windows", env)
    if test:
        test_native(env)
    stage_licenses(sdk, media)
    stage_notices(media, env)
    # Put the PE icon in the staging tree so cross builds never write objects into cmd/desktop.
    source = work / "desktop"
    shutil.copytree(ROOT / "cmd/desktop", source)
    shutil.copy(HERE / "Fily.manifest", source)
    (source / "icon.rc").write_text('1 ICON "icon.ico"\n1 24 "Fily.manifest"\n', encoding="ascii")
    run(env["WINDRES"], "-i", "icon.rc", "-o", "icon_windows_amd64.syso", cwd=source)
    run("go", "build", "-buildvcs=false", "-tags=faceopencv,customenv", "-trimpath",
        linker_flags(version, commit) + " -H=windowsgui",
        "-o", payload / "Fily.exe", ".", cwd=source, env=link_sdk(env, sdk, "windows"))
    opencv_dll = stage_windows_runtime(payload, sdk, env)
    if os.name == "nt":
        verify_app(payload / "Fily.exe", version, commit)
    name = f"{installer_prefix(version, commit)}-Windows-x64-Setup.exe"
    nsis = shutil.which("makensis") or Path(os.environ.get("ProgramFiles(x86)", "")) / "NSIS/makensis.exe"
    prefix = "/" if os.name == "nt" else "-"
    run(nsis, prefix + "V2", prefix + "DVERSION=" + version, prefix + "DICON=" + str(icon),
        prefix + "DOPENCV_DLL=" + opencv_dll,
        prefix + "DPAYLOAD=" + str(payload), prefix + "DOUTPUT=" + str(work / name), HERE / "installer.nsi")
    return work / name, media


def linux(work, dist, version, commit, test):
    arch = {"x86_64": "x64", "amd64": "x64", "aarch64": "arm64", "arm64": "arm64"}[platform.machine()]
    stage = work / "fily"
    stage.mkdir()
    shutil.copytree(dist, stage / "dist")
    media = stage / "media"
    media.mkdir()
    env = compiler_env("linux")
    heif_lib = stage_heif(work / "heif", media, CACHE, env, target="linux")
    stage_libraw(work / "libraw", media, CACHE, env, "linux")
    vips, env = build_unix_vips(work, media, CACHE, heif_lib, env, target="linux")
    sdk = build_sdk(CACHE, "linux", env)
    runtime_dirs = [str(vips / "lib"), str(heif_lib)]
    if test:
        test_env = link_unix_vips(env, vips)
        test_dirs = [*runtime_dirs, *([test_env["LD_LIBRARY_PATH"]] if test_env.get("LD_LIBRARY_PATH") else [])]
        test_env["LD_LIBRARY_PATH"] = os.pathsep.join(test_dirs)
        test_native(test_env)
    stage_licenses(sdk, media)
    stage_notices(media, env, package="./cmd/server")
    build_env = link_unix_vips(link_sdk(env, sdk, "linux"), vips)
    build_dirs = [str(sdk / "lib"), *runtime_dirs, *([build_env["LD_LIBRARY_PATH"]] if build_env.get("LD_LIBRARY_PATH") else [])]
    build_env["LD_LIBRARY_PATH"] = os.pathsep.join(build_dirs)
    run("go", "build", "-buildvcs=false", "-tags=faceopencv,customenv", "-trimpath",
        linker_flags(version, commit),
        "-o", stage / "fily", "./cmd/server", env=build_env)
    # The face worker uses the vips CLI for formats outside OpenCV's codecs, including HEIC.
    shutil.copyfile(vips / "bin/vips", stage / "vips")
    (stage / "vips").chmod(0o755)
    binaries = [stage / "fily", stage / "vips"]
    check_linux_vips(binaries, vips, heif_lib, extra_search=[sdk / "lib"])
    lib_dir = stage / "lib"
    bundle_linux_libs(binaries, lib_dir, [sdk / "lib", vips / "lib", heif_lib])
    for prefix in ("libvips.so", "libheif.so", "libde265.so", "libopencv_world.so"):
        if not any(lib_dir.glob(prefix + "*")):
            raise ValueError(f"Missing packaged {prefix} in {lib_dir}")
    check_image_libraries(media, lib_dir)
    # Verify with upstream Jellyfin FFmpeg in a temporary copy without shipping FFmpeg in the archive.
    verify_dir = work / "verify-linux"
    shutil.copytree(stage, verify_dir)
    stage_ffmpeg(verify_dir / "media", f"linux-{arch}", CACHE)
    verify_app(verify_dir / "fily", version, commit)
    name = f"{installer_prefix(version, commit)}-Linux-{arch}.tar.gz"
    archive = work / name
    with tarfile.open(archive, "w:gz") as tar:
        tar.add(stage, arcname="fily")
    return archive, media


def media_sources(installer, media, target):
    base = installer.name
    for suffix in (".tar.gz", "-Setup.exe", ".exe", ".dmg"):
        if base.endswith(suffix):
            base = base.removesuffix(suffix)
            break
    path = installer.with_name(base + "-media-sources.zip")
    archives = [vips_source(CACHE), libraw_source(CACHE), *source_archives(CACHE, target)]
    if target != "linux":
        archives.insert(0, CACHE / SOURCE)
    with ZipFile(path, "w") as bundle:
        for archive in archives:
            bundle.write(archive, archive.name)
        for name in ("LICENSE", "NOTICE"):
            bundle.write(ROOT / name, name)
        for script in [*HERE.glob("*.py"), HERE / "opencv.cmake"]:
            bundle.write(script, f"packaging/desktop/{script.name}")
        for notice in [*media.glob("FFmpeg.*"), *media.glob("versions.json")]:
            bundle.write(notice, notice.name)
        vips = VIPS_WINDOWS if target == "windows" else f"{VIPS_VERSION} (Meson, see vips_sdk.py)"
        if target == "linux":
            details = (
                "Includes libvips, libheif, libde265, LibRaw and Fily build scripts.\n"
                "FFmpeg and FFprobe are not distributed inside the Linux archive; "
                "install.sh and Docker fetch upstream Jellyfin FFmpeg directly.\n"
                "This archive is partial. External libraries linked by libvips are not all included.\n"
            )
        else:
            details = (
                "Includes Jellyfin FFmpeg and its builder directory, libheif, libde265, LibRaw and Fily build scripts.\n"
                "See FFmpeg.README for release details and build configuration.\n"
                "This archive is partial. External libraries linked by FFmpeg and libvips are not all included.\n"
            )
        bundle.writestr("README.txt",
            f"Media sources for {installer.name}\nlibvips: {vips}\n\n"
            + details +
            "Review the corresponding sources and third-party license terms before redistribution.\n")
    return path


def build_sdks_only(work, target):
    env = compiler_env(target)
    if target == "windows":
        vips_archive = stage_windows_vips(work / "media", CACHE)
        build_heif_sdk(CACHE, env, vips_archive=vips_archive, target="windows")
        build_libraw_sdk(CACHE, "windows", env)
        build_sdk(CACHE, "windows", env)
        return
    heif_sdk = build_heif_sdk(CACHE, env, target=target)
    build_libraw_sdk(CACHE, target, env)
    build_unix_vips(work, None, CACHE, heif_sdk / "lib", env, target=target)
    build_sdk(CACHE, target, env)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=("macos", "windows", "linux"))
    parser.add_argument("--test", action="store_true", help="Run native Go tests with the build SDK.")
    parser.add_argument("--dist", type=Path, help="Use a pre-exported web/out directory instead of running npm.")
    parser.add_argument("--sdk-only", action="store_true", help="Build and populate cached native C/C++ SDKs only.")
    args = parser.parse_args()
    if args.target == "macos" and sys.platform != "darwin":
        parser.error("Build the DMG on macOS.")
    if args.target == "linux" and not sys.platform.startswith("linux"):
        parser.error("Build the Linux archive on Linux.")
    if args.test and args.target == "windows" and os.name != "nt":
        parser.error("Run the Windows tests on Windows.")
    if args.dist and not (args.dist / "index.html").is_file():
        parser.error(f"Missing index.html in --dist directory: {args.dist}")
    BUILD.mkdir(exist_ok=True)
    if args.sdk_only:
        print(f"Warming native C/C++ SDK cache for {args.target}", flush=True)
        with tempfile.TemporaryDirectory(dir=BUILD, prefix="_sdk-") as tmp:
            build_sdks_only(Path(tmp), args.target)
        return
    commit = os.environ.get("FILY_BUILD_COMMIT") or subprocess.check_output(
        ["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    base = re.search(r'^const Version = "(\d+\.\d+\.\d+)"$', (ROOT / "pkg/pkg.go").read_text(), re.M)[1]
    version = build_version(base, commit, os.environ.get("FILY_DEV_RUN"))
    print(f"Building Fily {version} from {commit}", flush=True)
    # Keep Go files in unpacked third-party sources out of go test ./... during builds.
    with tempfile.TemporaryDirectory(dir=BUILD, prefix="_package-") as tmp:
        work = Path(tmp)
        dist = args.dist.resolve() if args.dist else web_export(work, commit, version, desktop=(args.target != "linux"))
        build = {"macos": macos, "windows": windows, "linux": linux}[args.target]
        installer, media = build(work, dist, version, commit, args.test)
        sources = media_sources(installer, media, args.target)
        for artifact in (installer, sources):
            output = BUILD / artifact.name
            checksum = f"{digest(artifact)}  {output.name}\n"
            artifact.replace(output)
            output.with_name(output.name + ".sha256").write_text(checksum, encoding="ascii")
            print(output)


if __name__ == "__main__":
    main()
