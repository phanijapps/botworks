#!/usr/bin/env bash
# Explicit operator installation. All downloads are confined to the speech store.
set -euo pipefail
root="${ZBOT_HOME:-$HOME/.zbot}/models/speech/vibevoice"
source_revision=16fb2cb1217c9934a886e1948ffb06120caa2df5
model_revision=6bce5f06044837fe6d2c5d7a71a84f0416bd57e4
tokenizer_revision=060db6499f32faf8b98477b0a26969ef7d8b9987
model_hash=7758b150b8139deb48ac1ff6f181f745c8fedd5511232fd974b3eb217d83b514
mkdir -p "$root/model" "$root/qwen-tokenizer"
if [[ ! -d "$root/source/.git" ]]; then
  git init "$root/source"
  git -C "$root/source" remote add origin https://github.com/microsoft/VibeVoice.git
  git -C "$root/source" fetch --depth 1 origin "$source_revision"
  git -C "$root/source" checkout --detach "$source_revision"
fi
[[ "$(git -C "$root/source" rev-parse HEAD)" == "$source_revision" ]]
[[ -z "$(git -C "$root/source" status --porcelain --untracked-files=all)" ]]
if [[ ! -x "$root/runtime/bin/python" ]]; then
  uv venv --python 3.11 "$root/runtime"
fi
uv pip install --python "$root/runtime/bin/python" --no-deps --index https://download.pytorch.org/whl/cu128 'torch==2.7.0+cu128'
# Resolve the CUDA dependencies from PyPI separately from the PyTorch wheel.
"$root/runtime/bin/python" - <<'PYDEPS' > "$root/torch-requirements.txt"
from importlib.metadata import metadata
for requirement in metadata("torch").get_all("Requires-Dist"):
    if "extra ==" not in requirement:
        print(requirement)
PYDEPS
uv pip install --python "$root/runtime/bin/python" -r "$root/torch-requirements.txt" 'transformers==4.51.3' 'accelerate==1.16.0' 'diffusers==0.39.0' llvmlite numba tqdm numpy scipy librosa ml-collections absl-py pydub

download() {
  local remote="$1" destination="$2"
  if [[ ! -f "$destination" ]]; then
    curl --fail --location --retry 2 --continue-at - -o "$destination.part" "$remote"
    mv "$destination.part" "$destination"
  fi
}
for file in config.json preprocessor_config.json model.safetensors; do
  download "https://huggingface.co/microsoft/VibeVoice-Realtime-0.5B/resolve/$model_revision/$file" "$root/model/$file"
done
echo "$model_hash  $root/model/model.safetensors" | sha256sum --check
for file in tokenizer.json tokenizer_config.json vocab.json merges.txt config.json; do
  download "https://huggingface.co/Qwen/Qwen2.5-0.5B/resolve/$tokenizer_revision/$file" "$root/qwen-tokenizer/$file"
done
# Small artifacts are checked against their pinned repository Git blob IDs.
while read -r digest file; do
  [[ "$(git hash-object "$root/$file")" == "$digest" ]]
done <<'HASHES'
742245da1dbf39a3d2f9d00899b3a7cd3d3dd692 model/config.json
a9e96de2e59454e3896969a8c6d04a52a63c7e17 model/preprocessor_config.json
20024bfe7c83998e9aeaf98a0cd6a2ce6306c2f0 qwen-tokenizer/merges.txt
443909a61d429dff23010e5bddd28ff530edda00 qwen-tokenizer/tokenizer.json
ba7e4c5637b9732dadcd66286ce48334e8b31e9e qwen-tokenizer/tokenizer_config.json
4783fe10ac3adce15ac8f358ef5462739852c569 qwen-tokenizer/vocab.json
141506237b9022c4ab3e01734cfafb9310b57d2d qwen-tokenizer/config.json
HASHES
install -m 644 "$(dirname "$0")/vibevoice-server.py" "$root/server.py"
if [[ "${1:-}" == "--start" ]]; then
  cat > "$root/botworks-vibevoice.service" <<UNIT
[Unit]
Description=Botworks local VibeVoice speech engine

[Service]
ExecStart="$root/runtime/bin/python" "$root/server.py" --root "$root"
Restart=on-failure
RestartSec=5
TimeoutStopSec=15
Environment="PYTHONPATH=$root/source"
Environment=HF_HUB_OFFLINE=1
Environment=TRANSFORMERS_OFFLINE=1

[Install]
WantedBy=default.target
UNIT
  systemctl --user enable --now "$root/botworks-vibevoice.service"
else
  echo "Start the local service with: PYTHONPATH=$root/source $root/runtime/bin/python $root/server.py --root $root"
fi
echo "Register VibeVoice-Realtime-0.5B in Settings → Speech using http://127.0.0.1:8798/v1/audio/speech."
