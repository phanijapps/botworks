"""Local OpenAI-compatible WAV endpoint for the pinned VibeVoice model."""
import argparse
import copy
import io
import json
import os
from pathlib import Path
import select
import subprocess
import time
import wave
from http.server import BaseHTTPRequestHandler, HTTPServer

os.environ["HF_HUB_OFFLINE"] = "1"
os.environ["TRANSFORMERS_OFFLINE"] = "1"
os.environ["HF_HUB_DISABLE_TELEMETRY"] = "1"

import numpy as np
import torch
from transformers.cache_utils import DynamicCache
from transformers.modeling_outputs import BaseModelOutputWithPast
from vibevoice.modular.modeling_vibevoice_streaming_inference import (
    VibeVoiceStreamingForConditionalGenerationInference,
)
from vibevoice.modular.modular_vibevoice_text_tokenizer import VibeVoiceTextTokenizerFast
from vibevoice.processor.vibevoice_streaming_processor import VibeVoiceStreamingProcessor
from vibevoice.processor.vibevoice_tokenizer_processor import VibeVoiceTokenizerProcessor

MODEL = "VibeVoice-Realtime-0.5B"
SAMPLE_RATE = 24000
MAX_WAV_BYTES = 12 * 1024 * 1024


class Synthesizer:
    def __init__(self, root):
        tokenizer = VibeVoiceTextTokenizerFast.from_pretrained(
            str(root / "qwen-tokenizer"), local_files_only=True
        )
        self.processor = VibeVoiceStreamingProcessor(
            tokenizer=tokenizer, audio_processor=VibeVoiceTokenizerProcessor()
        )
        self.model = VibeVoiceStreamingForConditionalGenerationInference.from_pretrained(
            str(root / "model"), local_files_only=True, torch_dtype=torch.bfloat16,
            device_map="cuda", attn_implementation="sdpa",
        )
        self.model.eval()
        self.model.set_ddpm_inference_steps(num_steps=5)
        self.voices = {
            path.stem.lower(): path
            for path in sorted((root / "source/demo/voices/streaming_model").rglob("*.pt"))
        }
        if not self.voices:
            raise RuntimeError("No bundled VibeVoice voice presets found")
        self.cache = {}

    @torch.inference_mode()
    def generate(self, text, voice, speed, stopped):
        if voice not in self.cache:
            with torch.serialization.safe_globals([BaseModelOutputWithPast, DynamicCache]):
                self.cache[voice] = torch.load(
                    self.voices[voice], map_location="cuda", weights_only=True
                )
        prompt = self.cache[voice]
        inputs = self.processor.process_input_with_cached_prompt(
            text=text, cached_prompt=prompt, padding=True, return_tensors="pt",
            return_attention_mask=True,
        )
        inputs = {key: value.to("cuda") if torch.is_tensor(value) else value
                  for key, value in inputs.items()}
        result = self.model.generate(
            **inputs, max_new_tokens=1200, cfg_scale=1.5, tokenizer=self.processor.tokenizer,
            generation_config={"do_sample": False}, verbose=False,
            all_prefilled_outputs=copy.deepcopy(prompt), stop_check_fn=stopped,
        )
        if stopped() or not result.speech_outputs or result.speech_outputs[0] is None:
            raise RuntimeError("Speech generation interrupted")
        if result.reach_max_step_sample is not None and result.reach_max_step_sample.any():
            raise RuntimeError("Speech generation exceeded the model limit")
        pcm = result.speech_outputs[0].detach().float().cpu().numpy().reshape(-1)
        samples = (np.clip(pcm, -1, 1) * 32767).astype("<i2")
        if samples.size == 0:
            raise RuntimeError("No generated speech")
        if speed != 1:
            samples = subprocess.run(
                ["ffmpeg", "-v", "error", "-f", "s16le", "-ar", str(SAMPLE_RATE),
                 "-ac", "1", "-i", "pipe:0", "-af", f"atempo={speed}",
                 "-f", "s16le", "pipe:1"],
                input=samples.tobytes(), capture_output=True, check=True, timeout=5,
            ).stdout
        else:
            samples = samples.tobytes()
        if len(samples) + 44 > MAX_WAV_BYTES:
            raise RuntimeError("Generated speech exceeds the audio limit")
        buffer = io.BytesIO()
        with wave.open(buffer, "wb") as wav:
            wav.setnchannels(1)
            wav.setsampwidth(2)
            wav.setframerate(SAMPLE_RATE)
            wav.writeframes(samples)
        return buffer.getvalue()


class SpeechHandler(BaseHTTPRequestHandler):
    def setup(self):
        super().setup()
        self.connection.settimeout(5)

    def log_message(self, *_):
        # Requests may contain private conversation text.
        pass

    def reply(self, status, body, kind="application/json"):
        self.send_response(status)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def local_request(self):
        return (self.headers.get("Host") == f"127.0.0.1:{self.server.server_port}"
                and self.headers.get("Origin") is None)

    def do_GET(self):
        if not self.local_request():
            self.reply(403, b"{}")
            return
        if self.path != "/healthz":
            self.reply(404, b"{}")
            return
        self.reply(200, json.dumps({"model": MODEL, "voices": list(self.server.synth.voices)}).encode())

    def do_POST(self):
        if not self.local_request() or self.headers.get_content_type() != "application/json":
            self.reply(403, b"{}")
            return
        if self.path != "/v1/audio/speech":
            self.reply(404, b"{}")
            return
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if not 0 < size <= 8192:
                raise ValueError()
            request = json.loads(self.rfile.read(size))
            text = request["input"]
            voice = request["voice"]
            speed = float(request.get("speed", 1))
            if (request["model"] != MODEL or request.get("response_format", "wav") != "wav"
                    or not isinstance(text, str) or not 0 < len(text.strip()) <= 600
                    or voice not in self.server.synth.voices or not 0.5 <= speed <= 2):
                raise ValueError()
        except (KeyError, TypeError, ValueError):
            self.reply(400, b'{"error":"Invalid speech request"}')
            return
        deadline = time.monotonic() + 40

        def stopped():
            return time.monotonic() > deadline or bool(select.select([self.connection], [], [], 0)[0])

        try:
            wav = self.server.synth.generate(text, voice, speed, stopped)
            self.reply(200, wav, "audio/wav")
        except (BrokenPipeError, ConnectionResetError):
            pass
        except Exception as exc:
            # Log only the exception class, never input or output.
            print(f"Speech generation failed: {type(exc).__name__}", flush=True)
            try:
                self.reply(503, b'{"error":"Speech generation failed"}')
            except OSError:
                pass


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", type=Path, required=True)
    parser.add_argument("--port", type=int, default=8798)
    args = parser.parse_args()
    if not torch.cuda.is_available():
        raise RuntimeError("CUDA is required for this VibeVoice profile")
    synth = Synthesizer(args.root)
    with HTTPServer(("127.0.0.1", args.port), SpeechHandler) as server:
        server.synth = synth
        print("VibeVoice ready on local loopback", flush=True)
        server.serve_forever()


if __name__ == "__main__":
    main()
