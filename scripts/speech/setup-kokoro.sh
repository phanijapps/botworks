#!/usr/bin/env bash
# Explicit local operator setup. Never called by the daemon or during playback.
set -euo pipefail
speech_home="${ZBOT_HOME:-$HOME/.zbot}/models/speech"
runtime="$speech_home/runtime"
model_root="$speech_home/models"
model_name=kokoro-int8-multi-lang-v1_1
archive_hash=259c9c8bc906d6078e4e0570421885dabb68b539c2f970fcbb890a58eeaf3e9c
voices="0:Maple, 1:Sol, 2:Vale"
if [[ "${1:-}" == "--classic" ]]; then
  model_name=kokoro-int8-multi-lang-v1_0
  archive_hash=72c347230107ef8a31098ec4d468a605244beef5f1ed00db97efa13518800653
  voices="3:Heart, 11:Adam, 15:Liam, 17:Onyx, 20:Alice, 24:Daniel"
fi
mkdir -p "$model_root"
if [[ ! -x "$runtime/bin/python" ]]; then
  python3 -m venv "$runtime"
  "$runtime/bin/python" -m pip install sherpa-onnx==1.13.8
fi
"$runtime/bin/python" -c 'import importlib.metadata; assert importlib.metadata.version("sherpa-onnx") == "1.13.8"'
if [[ ! -d "$model_root/$model_name" ]]; then
  staging=$(mktemp -d "$model_root/.kokoro-XXXXXX")
  trap 'rm -rf -- "$staging"' EXIT
  curl --fail --location --retry 2 -o "$staging/model.tar.bz2" "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/$model_name.tar.bz2"
  echo "$archive_hash  $staging/model.tar.bz2" | sha256sum --check
  python3 - "$staging" <<'PY'
import sys, tarfile
from pathlib import Path
root = Path(sys.argv[1])
with tarfile.open(root / 'model.tar.bz2') as archive:
    archive.extractall(root, filter='data')
PY
  mv "$staging/$model_name" "$model_root/$model_name"
fi
echo "Local Kokoro files are ready in $model_root/$model_name."
echo "Register the model in Settings → Speech, with engine Sherpa-ONNX, voices $voices."
