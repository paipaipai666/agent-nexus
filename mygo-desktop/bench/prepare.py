import argparse
import hashlib
import json
import os
import shutil
import subprocess
import tempfile
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
DESKTOP = ROOT / "desktop"
BUILD = ROOT / "mygo-desktop/build"
WORK = BUILD / "comparison"
LOG = ROOT / "log/2026-12-18-desktop-benchmark"


def digest(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def prepare(stream_baseline=False):
    if os.name != "nt":
        raise SystemExit("Requires Windows x64 and WebView2")
    LOG.mkdir(exist_ok=True, parents=True)
    WORK.mkdir(exist_ok=True, parents=True)
    electron = DESKTOP / "node_modules/electron"
    version = json.loads((electron / "package.json").read_text())["version"]
    name = f"electron-v{version}-win32-x64.zip"
    expected = json.loads((electron / "checksums.json").read_text())[name]
    cache = Path(os.environ["LOCALAPPDATA"]) / "electron/Cache"
    archive = next((p for p in cache.rglob(name) if digest(p) == expected), None)
    if not archive:
        raise SystemExit(f"No verified {name} in {cache}")
    with zipfile.ZipFile(archive) as z:
        z.extractall(WORK / "electron")
    subprocess.run(["node", "mygo-desktop/build.mjs"], cwd=ROOT, check=True)
    with tempfile.TemporaryDirectory(dir=WORK) as temp:
        temp = Path(temp)
        for item in ["electron", "src", "public"]:
            shutil.copytree(DESKTOP / item, temp / item)
        for name in [
            "index.html",
            "package.json",
            "postcss.config.js",
            "tsconfig.json",
            "tailwind.config.ts",
            "vite.config.ts",
            "settings-labels.json",
        ]:
            shutil.copy2(DESKTOP / name, temp / name)
        link = temp / "node_modules"
        subprocess.run(
            [
                "node",
                "-e",
                'require("fs").symlinkSync(process.argv[1],process.argv[2],"junction")',
                str(DESKTOP / "node_modules"),
                str(link),
            ],
            check=True,
        )
        try:
            subprocess.run(
                ["node", "node_modules/vite/bin/vite.js", "build"], cwd=temp, check=True
            )
        finally:
            link.rmdir()
        for item in ["dist", "dist-electron"]:
            shutil.copytree(temp / item, WORK / item, dirs_exist_ok=True)
        shutil.copy2(temp / "package.json", WORK / "package.json")
    for name in ["mygo-desktop.exe", "agentnexus.exe"]:
        shutil.copy2(BUILD / name, WORK / name)
    if stream_baseline:
        subprocess.run(
            [
                "node",
                "node_modules/vite/bin/vite.js",
                "build",
                "--config",
                "vite.e2e.config.ts",
                "--outDir",
                str(WORK / "web"),
                "--emptyOutDir",
            ],
            cwd=DESKTOP,
            check=True,
        )
    else:
        shutil.copytree(BUILD / "web", WORK / "web", dirs_exist_ok=True)
    probe = (HERE / "probe.js").read_text(encoding="utf8")
    for folder in ["dist", "web"]:
        path = WORK / folder / "index.html"
        html = path.read_text(encoding="utf8")
        assert html.count("<head>") == 1
        path.write_text(
            html.replace("<head>", "<head><script>" + probe + "</script>"),
            encoding="utf8",
        )
    files = [
        WORK / name
        for name in [
            "agentnexus.exe",
            "mygo-desktop.exe",
            "electron/electron.exe",
            "dist-electron/main.js",
            "dist-electron/preload.js",
        ]
    ]
    for base in ["web", "dist"]:
        files += [WORK / base / "index.html", *(WORK / base / "assets").glob("*")]
    files += list(HERE.glob("*.js")) + list(HERE.glob("*.py"))
    manifest = {
        "stream_baseline": stream_baseline,
        "electron": version,
        "archive_sha256": expected,
        "sha256": {str(f.relative_to(ROOT)): digest(f) for f in files},
    }
    (LOG / "manifest.json").write_text(json.dumps(manifest, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--stream-baseline", action="store_true")
    prepare(parser.parse_args().stream_baseline)
