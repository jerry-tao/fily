"""Exercise the packaged desktop worker with a fresh model directory and GoCV's sample face."""

import argparse
import base64
import hashlib
import json
import math
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

from samples import ROOT, generate_samples

MODELS = {
    "face_detection_yunet_2023mar.onnx": "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4",
    "face_recognition_sface_2021dec.onnx": "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79",
}


def verify_worker(binary):
    module = subprocess.check_output(["go", "list", "-m", "-f", "{{.Dir}}", "gocv.io/x/gocv"], cwd=ROOT, text=True).strip()
    # Resolve the fixture before hiding all developer and package-manager executables.
    fixture = Path(module) / "images/face.jpg"
    env = {**os.environ, "PATH": str(Path(os.environ["SystemRoot"]) / "System32") if os.name == "nt" else "/usr/bin:/bin"}
    for key in ("VIPSHOME", "DYLD_LIBRARY_PATH", "DYLD_FALLBACK_LIBRARY_PATH", "LD_LIBRARY_PATH"):
        env.pop(key, None)
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        models = folder / "人脸 models"
        image = folder / "照片 sample.jpg"
        shutil.copyfile(fixture, image)
        heic = folder / "照片 sample.heic"
        generate_samples(binary, folder)
        (folder / "test.heic").rename(heic)
        requests = [json.dumps({"ID": i, "Path": str(path)}) for i, path in enumerate((image, heic), 1)]
        proc = subprocess.run([binary.resolve(), "face-worker", models], cwd=folder, env=env, timeout=90,
                              input="\n".join(requests) + "\n",
                              stdout=subprocess.PIPE, encoding="utf-8", check=True)
        ready, result, heic_result = [json.loads(line) for line in proc.stdout.splitlines()]
        if ready["Version"] != "yunet-2023mar+sface-2021dec-v1" or ready.get("Error"):
            raise ValueError(f"Worker initialization failed: {ready}")
        if result["ID"] != 1 or result.get("Error") or not result.get("Faces"):
            raise ValueError(f"Face inference failed: {result.get('Error') or 'no detection'}")
        if heic_result["ID"] != 2 or heic_result.get("Error"):
            raise ValueError(f"HEIC inference failed: {heic_result.get('Error')}")
        face = result["Faces"][0]
        vector = face["Vector"]
        if (len(vector) != 128 or not all(map(math.isfinite, vector)) or not any(vector)
                or not base64.b64decode(face["Thumbnail"]).startswith(b"\xff\xd8")):
            raise ValueError("Invalid SFace embedding or aligned face thumbnail")
        for name, sha in MODELS.items():
            if hashlib.sha256((models / name).read_bytes()).hexdigest() != sha:
                raise ValueError(f"Invalid packaged model: {name}")
    print("Verified offline YuNet detection, SFace embedding, HEIC decoding and both model hashes.", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    verify_worker(parser.parse_args().binary)
