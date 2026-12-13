"""Build a universal .app using native macOS tools or Wails' purego cross build."""

import argparse
import json
import os
from pathlib import Path
import plistlib
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[1]
NAME = "SkillDock"
VERSION = json.loads((ROOT / "frontend/package.json").read_text(encoding="utf-8"))["version"]
ARCHES = {"amd64": 0x01000007, "arm64": 0x0100000C}


def run(*args, **options):
    subprocess.run(args, cwd=ROOT, check=True, **options)


def build_slice(arch, directory, cross):
    path = directory / arch
    tags = "production,purego" if cross else "production"
    env = dict(os.environ, GOOS="darwin", GOARCH=arch,
               CGO_ENABLED="0" if cross else "1", MACOSX_DEPLOYMENT_TARGET="12.0")
    flags = "-s -w" if cross else "-s -w -extldflags=-mmacosx-version-min=12.0"
    run("go", "build", "-trimpath", "-buildvcs=false", "-tags", tags,
        "-ldflags", flags, "-o", path, ".", env=env)
    return path


def universal(slices, destination):
    # Mach-O fat_header and fat_arch are big-endian. Both architectures use
    # a 16 KiB alignment, including arm64 on Apple Silicon.
    alignment = 14
    records = []
    with destination.open("wb") as output:
        output.write(struct.pack(">II", 0xCAFEBABE, len(slices)))
        output.seek(8 + 20 * len(slices))
        for arch, path in slices.items():
            with path.open("rb") as binary:
                magic, cpu, subtype, kind = struct.unpack("<IIII", binary.read(16))
                if (magic, cpu, kind) != (0xFEEDFACF, ARCHES[arch], 2):
                    raise ValueError(f"Expected an executable Mach-O for {arch}")
                offset = (output.tell() + (1 << alignment) - 1) >> alignment << alignment
                records.append((cpu, subtype, offset, path.stat().st_size, alignment))
                output.seek(offset)
                binary.seek(0)
                shutil.copyfileobj(binary, output)
        output.seek(8)
        for record in records:
            output.write(struct.pack(">IIIII", *record))
    destination.chmod(0o755)


def create_icon(target):
    # Use the PNG representations already embedded in the Windows icon.
    ico = (ROOT / "skilldock.ico").read_bytes()
    chunks = []
    for i in range(struct.unpack_from("<H", ico, 4)[0]):
        width, size, offset = struct.unpack_from("<B7xII", ico, 6 + 16 * i)
        icon_type = {16: b"icp4", 32: b"icp5", 64: b"icp6", 128: b"ic07", 0: b"ic08"}.get(width)
        if icon_type and ico[offset:offset+4] == b"\x89PNG":
            chunks.append(struct.pack(">4sI", icon_type, size + 8) + ico[offset:offset+size])
    if not chunks:
        raise ValueError("No PNG representations found in skilldock.ico")
    data = b"".join(chunks)
    target.write_bytes(struct.pack(">4sI", b"icns", len(data) + 8) + data)


def third_party_notices():
    goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], cwd=ROOT, text=True).strip())
    entries = {"Go": goroot / "LICENSE", "skills 1.10.1 (agent paths)": ROOT / "docs/skills-LICENSE.txt"}
    for module in ["github.com/wailsapp/wails/v3", "github.com/ebitengine/purego", "gopkg.in/yaml.v3"]:
        directory = subprocess.check_output(
            ["go", "list", "-m", "-f", "{{.Dir}}", module], cwd=ROOT, text=True
        ).strip()
        entries[module] = Path(directory) / "LICENSE"
        if (Path(directory) / "NOTICE").is_file():
            entries[module + " NOTICE"] = Path(directory) / "NOTICE"
    for package_name in ["react", "react-dom", "scheduler", "lucide-react"]:
        entries[package_name] = ROOT / "frontend/node_modules" / package_name / "LICENSE"
    return "\n\n".join(f"{name}\n{path.read_text(encoding='utf-8')}" for name, path in entries.items())


def package(bundle, output):
    with zipfile.ZipFile(output, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for file in sorted(bundle.rglob("*")):
            if not file.is_file():
                continue
            entry = zipfile.ZipInfo.from_file(file, file.relative_to(bundle.parent).as_posix())
            entry.create_system = 3
            mode = 0o755 if file.parent.name == "MacOS" else 0o644
            entry.external_attr = (stat.S_IFREG | mode) << 16
            archive.writestr(entry, file.read_bytes(), compress_type=zipfile.ZIP_DEFLATED)
        for name in ("LICENSE", "README.md", "README.zh-CN.md", "THIRD_PARTY_NOTICES.md",
                     "SECURITY.md", "CONTRIBUTING.md", "CODE_OF_CONDUCT.md", "CHANGELOG.md",
                     "frontend/public/assets/skilldock.png", "docs/development.md", "docs/privacy.md",
                     "docs/images/overview.png", "docs/images/diff.png", "docs/images/activity.png",
                     "docs/lucide-LICENSE.txt", "docs/skills-LICENSE.txt"):
            archive.write(ROOT / name, name)
        archive.writestr("THIRD-PARTY-LICENSES.txt", third_party_notices())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--rcodesign", help="Path to rcodesign for ad-hoc signing outside macOS")
    args = parser.parse_args()
    cross = sys.platform != "darwin"
    if cross and not args.rcodesign:
        parser.error("Cross-building the test bundle requires --rcodesign PATH")
    run(shutil.which("npm") or "npm", "--prefix", "frontend", "run", "build")
    dist = ROOT / "dist"
    dist.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="skilldock-mac-", dir=dist) as temp:
        stage = Path(temp)
        bundle = stage / f"{NAME}.app"
        contents = bundle / "Contents"
        binary = contents / "MacOS" / NAME
        binary.parent.mkdir(parents=True)
        (contents / "Resources").mkdir()
        create_icon(contents / "Resources/SkillDock.icns")
        metadata = {
            "CFBundleName": NAME, "CFBundleDisplayName": NAME,
            "CFBundleIdentifier": "io.github.tsingchan.skilldock",
            "CFBundleExecutable": NAME, "CFBundleIconFile": "SkillDock.icns",
            "CFBundleVersion": VERSION, "CFBundleShortVersionString": VERSION,
            "CFBundlePackageType": "APPL", "CFBundleInfoDictionaryVersion": "6.0",
            "LSMinimumSystemVersion": "12.0", "NSHighResolutionCapable": True,
            "NSPrincipalClass": "NSApplication",
        }
        (contents / "Info.plist").write_bytes(plistlib.dumps(metadata))
        binaries = {arch: build_slice(arch, stage, cross) for arch in ARCHES}
        universal(binaries, binary)
        if cross:
            run(args.rcodesign, "sign", "--timestamp-url", "none", bundle)
        else:
            run("codesign", "--force", "--sign", "-", bundle)
            run("codesign", "--verify", "--deep", "--strict", bundle)
            # lipo treats everything after -verify_arch as an architecture.
            run("lipo", binary, "-verify_arch", "arm64", "x86_64")
            actual = subprocess.check_output([binary, "-version"], cwd=ROOT, text=True).strip()
            if actual != VERSION:
                raise ValueError(f"Expected SkillDock {VERSION}, got {actual!r}")
        output = dist / f"SkillDock-{VERSION}-macos-universal.zip"
        archive = stage / output.name
        package(bundle, archive)
        archive.replace(output)
        print(output)


if __name__ == "__main__":
    main()
