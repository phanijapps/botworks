"""Read a JSON-lines speech request; emit base64 WAV segments to stdout."""
import array
import base64
import glob
import io
import json
import os
import sys
import wave

import sherpa_onnx


def run():
    args = json.loads(sys.stdin.readline())
    directory = args["directory"]
    kind = args["engine"]
    files = sorted(glob.glob(os.path.join(directory, "*.onnx")))
    model = next((p for p in files if p.endswith(".int8.onnx")), files[0])
    data = os.path.join(directory, "espeak-ng-data")
    tokens = os.path.join(directory, "tokens.txt")
    if kind == "sherpa-onnx":
        lexicons = sorted(glob.glob(os.path.join(directory, "lexicon*.txt")))
        # The multilingual package has separate US and UK lexicons.
        preferred = "lexicon-us-en.txt"
        if os.path.isfile(os.path.join(directory, preferred)):
            lexicons = [p for p in lexicons if os.path.basename(p) not in ("lexicon-gb-en.txt", "lexicon-us-en.txt") or os.path.basename(p) == preferred]
        config = sherpa_onnx.OfflineTtsModelConfig(
            kokoro=sherpa_onnx.OfflineTtsKokoroModelConfig(
                model=model, voices=os.path.join(directory, "voices.bin"),
                tokens=tokens, data_dir=data, lexicon=",".join(lexicons)),
            num_threads=4, provider="cpu")
    else:
        config = sherpa_onnx.OfflineTtsModelConfig(
            vits=sherpa_onnx.OfflineTtsVitsModelConfig(
                model=model, tokens=tokens, data_dir=data),
            num_threads=4, provider="cpu")
    tts_config = sherpa_onnx.OfflineTtsConfig(model=config, max_num_sentences=1)
    if not tts_config.validate():
        raise ValueError("invalid local speech model")
    tts = sherpa_onnx.OfflineTts(tts_config)
    sid = int(args["voice"])
    speed = float(args["speed"])
    for line in sys.stdin:
        text = json.loads(line)
        audio = tts.generate(text, sid=sid, speed=speed)
        samples = array.array("h", (max(-32768, min(32767, int(v * 32767))) for v in audio.samples))
        if sys.byteorder != "little":
            samples.byteswap()
        buffer = io.BytesIO()
        with wave.open(buffer, "wb") as output:
            output.setnchannels(1)
            output.setsampwidth(2)
            output.setframerate(audio.sample_rate)
            output.writeframes(samples.tobytes())
        print(base64.b64encode(buffer.getvalue()).decode("ascii"), flush=True)


if __name__ == "__main__":
    run()
