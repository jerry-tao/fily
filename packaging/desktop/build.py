"""Build an offline Fily installer from the current checkout."""

import argparse
import os
import platform
import plistlib
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from zipfile import ZipFile

from heif import source_archives, stage_heif
from media import SOURCE, VIPS_VERSION, VIPS_WINDOWS, digest, stage_ffmpeg, stage_windows_vips, vips_source
from opencv_sdk import build_sdk, compiler_env, link_sdk, stage_licenses, stage_windows_runtime
from verify_face import verify_worker
from verify_media import verify_media
from vips_sdk import build_macos_vips, check_image_libraries, check_macos_vips, link_macos_vips

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
BUILD = ROOT / "build"
CACHE = BUILD / "desktop-cache"


def run(*args, cwd=ROOT, env=None):
    subprocess.run(args, cwd=cwd, env=env, check=True)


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
    return f"-ldflags=-s -w -X {pkg}.Commit={commit} -X {pkg}.buildVersion={version}"


def web_export(work, commit, version):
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
    run(npm, "run", "build", cwd=web,
        env={**os.environ, "FILY_DESKTOP_EXPORT": "1", "FILY_BUILD_COMMIT": commit,
             "FILY_BUILD_VERSION": version})
    return web / "out"


def stage_notices(media, env):
    for name in ("LICENSE", "NOTICE"):
        shutil.copyfile(ROOT / name, media.parent / name)
    notices = media / "licenses"
    for name in ("LICENSE-yunet", "LICENSE-sface"):
        shutil.copyfile(ROOT / "pkg/face/models" / name, notices / name)
    # Collect licenses of Go modules actually used by this platform and build.
    fmt = "{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}\t{{.Dir}}{{end}}{{end}}"
    modules = subprocess.check_output(["go", "list", "-deps", "-tags=faceopencv,customenv",
                                       "-f", fmt, "./cmd/desktop"], cwd=ROOT, env=env, text=True)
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
    vips, env = build_macos_vips(work, media, CACHE, heif_lib, env)
    sdk = build_sdk(CACHE, "macos", env)
    if test:
        # Run before the temporary SDK is removed, using the same libvips as Fily.
        test_native(link_macos_vips(env, vips))
    stage_licenses(sdk, media)
    stage_notices(media, env)
    run("go", "build", "-tags=faceopencv,customenv", "-trimpath",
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
    run("go", "build", "-tags=faceopencv,customenv", "-trimpath",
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


def media_sources(installer, media, target):
    path = installer.with_name(installer.stem.removesuffix("-Setup") + "-media-sources.zip")
    with ZipFile(path, "w") as bundle:
        for archive in [CACHE / SOURCE, vips_source(CACHE), *source_archives(CACHE, target)]:
            bundle.write(archive, archive.name)
        for name in ("LICENSE", "NOTICE"):
            bundle.write(ROOT / name, name)
        for script in [*HERE.glob("*.py"), HERE / "opencv.cmake"]:
            bundle.write(script, f"packaging/desktop/{script.name}")
        for notice in [*media.glob("FFmpeg.*"), *media.glob("versions.json")]:
            bundle.write(notice, notice.name)
        vips = VIPS_WINDOWS if target == "windows" else f"{VIPS_VERSION} (Meson, see vips_sdk.py)"
        bundle.writestr("README.txt",
            f"Media sources for {installer.name}\nlibvips: {vips}\n\n"
            "Includes Jellyfin FFmpeg and its builder directory, libheif, libde265 and Fily build scripts.\n"
            "See FFmpeg.README for release details and build configuration.\n"
            "This archive is partial. External libraries linked by FFmpeg and libvips are not all included.\n"
            "Review the corresponding sources and third-party license terms before redistribution.\n")
    return path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=("macos", "windows"))
    parser.add_argument("--test", action="store_true", help="Run native Go tests with the build SDK.")
    args = parser.parse_args()
    if args.target == "macos" and sys.platform != "darwin":
        parser.error("Build the DMG on macOS.")
    if args.test and args.target == "windows" and os.name != "nt":
        parser.error("Run the Windows tests on Windows.")
    BUILD.mkdir(exist_ok=True)
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    base = re.search(r'^const Version = "(\d+\.\d+\.\d+)"$', (ROOT / "pkg/pkg.go").read_text(), re.M)[1]
    version = build_version(base, commit, os.environ.get("FILY_DEV_RUN"))
    print(f"Building Fily {version} from {commit}", flush=True)
    # Keep Go files in unpacked third-party sources out of go test ./... during builds.
    with tempfile.TemporaryDirectory(dir=BUILD, prefix="_package-") as tmp:
        work = Path(tmp)
        dist = web_export(work, commit, version)
        build = {"macos": macos, "windows": windows}[args.target]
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
