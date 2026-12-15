"""Offline Whisper worker. One JSON line per clip, no audio files or transcript logs."""
import base64
import json
import os
import re
import sys
from pathlib import Path

os.environ["HF_HUB_OFFLINE"] = "1"

import mlx_whisper
import numpy as np

from huggingface_hub import hf_hub_download

MODEL = Path(hf_hub_download("mlx-community/whisper-large-v3-turbo", "config.json",
                revision="a4aaeec0636e6fef84abdcbe3544cb2bf7e9f6fb", local_files_only=True)).parent
TERMS = "Switchboard, Codex, Claude, GitHub, Git, API, HTTP, JSON, SQL, SSH, CLI, TypeScript, Python, Go, Swift, Docker, Kubernetes, PostgreSQL, macOS, iOS"


def prompt(hints):
    # Preserve the project's ranking. Leave space in Whisper's previous-text
    # window for the common glossary, even with long generated identifiers.
    terms = []
    seen = set(TERMS.lower().split(", "))
    for hint in hints:
        if not re.fullmatch(r"[\w@][\w./@+#-]{1,39}", hint) or hint.lower() in seen:
            continue
        if sum(len(t.encode()) + 2 for t in terms + [hint]) > 132:
            break
        seen.add(hint.lower())
        terms.append(hint)
    return ", ".join([TERMS, *terms]) + "."


def recognize(req):
    pcm = np.frombuffer(base64.b64decode(req["pcm"], validate=True), dtype="<i2")
    if not pcm.size:
        # Exercise the decoder once, including Metal compilation.
        if not recognize.warm:
            decode(np.zeros(16000, np.float32), "en", [])
        return ""
    audio = pcm.astype(np.float32) / 32768
    if len(audio) < 2400 or np.max(np.abs(audio)) < 0.001:
        return ""
    return decode(audio, req["locale"][:2], req.get("hints") or [])


def decode(audio, language, hints):
    result = mlx_whisper.transcribe(
        audio, path_or_hf_repo=str(MODEL), language=language,
        initial_prompt=prompt(hints), condition_on_previous_text=False,
        temperature=0.0, verbose=None,
    )
    recognize.warm = True
    segments = result["segments"]
    if not segments or any(s["avg_logprob"] < -1 or s["compression_ratio"] > 2.4
                           or s["no_speech_prob"] > 0.8 for s in segments):
        return ""
    return result["text"].strip()


recognize.warm = False
if __name__ == "__main__":
    for line in sys.stdin.buffer:
        print(json.dumps({"text": recognize(json.loads(line))}), flush=True)
