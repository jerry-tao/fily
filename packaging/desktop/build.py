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

from heif import stage_heif
from media import stage_media
from opencv_sdk import build_sdk, compiler_env, link_sdk, stage_licenses, stage_windows_runtime
from verify_face import verify_worker

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
BUILD = ROOT / "build"
CACHE = BUILD / "desktop-cache"


def run(*args, cwd=ROOT, env=None):
    subprocess.run(args, cwd=cwd, env=env, check=True)


def web_export(work, commit):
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
        env={**os.environ, "FILY_DESKTOP_EXPORT": "1", "FILY_BUILD_COMMIT": commit})
    return web / "out"


def macos(work, dist, version, commit):
    arch = {"arm64": "arm64", "x86_64": "x64"}[platform.machine()]
    image = work / "image"
    app = image / "Fily.app"
    contents = app / "Contents"
    resources = contents / "Resources"
    mac = contents / "MacOS"
    mac.mkdir(parents=True)
    shutil.copytree(dist, resources / "dist")
    shutil.copy(HERE / "Fily.icns", resources)
    info = {"CFBundleIdentifier": "com.jerrytao.fily", "CFBundleName": "Fily",
            "CFBundleExecutable": "Fily", "CFBundleIconFile": "Fily.icns", "CFBundlePackageType": "APPL",
            "CFBundleVersion": version, "CFBundleShortVersionString": version, "LSUIElement": True}
    (contents / "Info.plist").write_bytes(plistlib.dumps(info))
    stage_media(resources / "media", f"darwin-{arch}", CACHE)
    env = compiler_env("macos")
    sdk = build_sdk(CACHE, "macos", env)
    stage_licenses(sdk, resources / "media")
    run("go", "build", "-tags=faceopencv,customenv", "-trimpath",
        f"-ldflags=-s -w -X github.com/jerry-tao/fily/pkg.Commit={commit} -extldflags=-Wl,-headerpad_max_install_names",
        "-o", mac / "Fily", "./cmd/desktop", env=link_sdk(env, sdk, "macos"))
    # libvips discovers optional codecs at runtime. Include the plugins as additional Mach-O roots.
    libs = Path(subprocess.check_output(["pkg-config", "--variable=libdir", "vips"], text=True).strip())
    # The face worker uses the vips CLI for formats outside OpenCV's codecs, including HEIC.
    shutil.copyfile(libs.parent / "bin/vips", mac / "vips")
    (mac / "vips").chmod(0o755)
    binaries = [mac / "Fily", mac / "vips"]
    for directory in libs.glob("vips-modules-*"):
        plugins = resources / "media" / "lib" / directory.name
        shutil.copytree(directory, plugins)
        binaries.extend(p for p in plugins.iterdir() if p.suffix in (".so", ".dylib"))
    fix = [arg for binary in binaries for arg in ("-x", binary)]
    frameworks = contents / "Frameworks"
    inner = "@executable_path/../Frameworks/"
    run("dylibbundler", "-b", "-ns", "-cd", "-d", frameworks, "-p", inner, "-s", sdk / "lib", *fix)
    for binary in [*frameworks.glob("*.dylib"), *binaries]:
        # dylibbundler maps every original LC_RPATH to the same directory.
        # Recent dyld rejects Mach-O files containing multiple identical entries.
        commands = subprocess.check_output(["otool", "-l", binary], text=True)
        count = commands.count(f"path {inner} (offset ")
        for _ in range(count - 1):
            run("install_name_tool", "-delete_rpath", inner, binary)
        if binary != mac / "Fily":
            run("codesign", "--force", "--sign", "-", binary)
    for binary in (resources / "media/bin").iterdir():
        run("codesign", "--force", "--sign", "-", binary)
    license_file = libs.parent / "LICENSE"
    if license_file.is_file():
        shutil.copy(license_file, resources / "media/libvips.LICENSE")
    run("codesign", "--force", "--sign", "-", app)
    run("codesign", "--verify", "--deep", "--strict", app)
    verify_worker(mac / "Fily")
    (image / "Applications").symlink_to("/Applications")
    name = f"Fily-{version}-macOS-{arch}.dmg"
    run("hdiutil", "create", "-quiet", "-volname", "Fily", "-format", "UDZO", "-srcfolder", image, work / name)
    return work / name


def windows(work, dist, version, commit):
    payload = work / "payload"
    shutil.copytree(dist, payload / "dist")
    icon = ROOT / "cmd" / "desktop" / "icon.ico"
    shutil.copy(icon, payload / "Fily.ico")
    vips_archive = stage_media(payload / "media", "win32-x64", CACHE)
    env = compiler_env("windows")
    stage_heif(work / "heif", payload / "media", CACHE, env, vips_archive)
    sdk = build_sdk(CACHE, "windows", env)
    stage_licenses(sdk, payload / "media")
    # Put the PE icon in the staging tree so cross builds never write objects into cmd/desktop.
    source = work / "desktop"
    shutil.copytree(ROOT / "cmd/desktop", source)
    shutil.copy(HERE / "Fily.manifest", source)
    (source / "icon.rc").write_text('1 ICON "icon.ico"\n1 24 "Fily.manifest"\n', encoding="ascii")
    run(env["WINDRES"], "-i", "icon.rc", "-o", "icon_windows_amd64.syso", cwd=source)
    run("go", "build", "-tags=faceopencv,customenv", "-trimpath",
        f"-ldflags=-s -w -X github.com/jerry-tao/fily/pkg.Commit={commit} -H=windowsgui",
        "-o", payload / "Fily.exe", ".", cwd=source, env=link_sdk(env, sdk, "windows"))
    stage_windows_runtime(payload, sdk, env)
    if os.name == "nt":
        verify_worker(payload / "Fily.exe")
    name = f"Fily-{version}-Windows-x64-Setup.exe"
    nsis = shutil.which("makensis") or Path(os.environ.get("ProgramFiles(x86)", "")) / "NSIS/makensis.exe"
    prefix = "/" if os.name == "nt" else "-"
    run(nsis, prefix + "V2", prefix + "DVERSION=" + version, prefix + "DICON=" + str(icon),
        prefix + "DPAYLOAD=" + str(payload), prefix + "DOUTPUT=" + str(work / name), HERE / "installer.nsi")
    return work / name


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=("macos", "windows"))
    args = parser.parse_args()
    if args.target == "macos" and sys.platform != "darwin":
        parser.error("Build the DMG on macOS.")
    BUILD.mkdir(exist_ok=True)
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    version = re.search(r'^const Version = "([\d.]+)"', (ROOT / "pkg/pkg.go").read_text(), re.M)[1]
    with tempfile.TemporaryDirectory(dir=BUILD, prefix="package-") as tmp:
        work = Path(tmp)
        dist = web_export(work, commit)
        installer = {"macos": macos, "windows": windows}[args.target](work, dist, version, commit)
        output = BUILD / installer.name
        installer.replace(output)
    print(output)


if __name__ == "__main__":
    main()
