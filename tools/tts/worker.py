"""One local speech model per process. stdout is reserved for framed PCM."""
import os
import sys
import json
import struct

# Some dependencies print progress during load, including from native code.
stream = os.fdopen(os.dup(1), "wb")
os.dup2(2, 1)
os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("HF_HUB_DISABLE_TELEMETRY", "1")


class Pocket:
    def __init__(self):
        import torch
        torch.set_num_threads(4)
        self.loaded = {}

    def load(self, pt):
        from pocket_tts import TTSModel
        language = "portuguese" if pt else "english"
        # Cache the voice with its language model. Reloading on every language
        # change can exceed the phone's one-second deadline for first audio.
        cold = language not in self.loaded
        if cold:
            model = TTSModel.load_model(language=language)
            if model.sample_rate != 24000:
                raise ValueError("unsupported sample rate")
            self.loaded[language] = model, model.get_state_for_audio_prompt("anna")
        self.model, self.voice = self.loaded[language]
        return cold

    def generate(self, text):
        for chunk in self.model.generate_audio_stream(self.voice, text):
            yield chunk.detach().flatten().clamp(-1, 1).mul(32767).short().numpy().astype("<i2", copy=False).tobytes()


class Qwen:
    def __init__(self):
        from mlx_audio.tts.utils import load_model
        self.model = load_model("mlx-community/Qwen3-TTS-12Hz-1.7B-CustomVoice-4bit")
        self.pt = None

    def load(self, pt):
        changed = self.pt != pt
        self.pt = pt
        return changed

    def generate(self, text):
        import numpy as np
        style = (
            "Fale em português brasileiro como uma colega de equipe simpática e animada, com um "
            "tom caloroso. Dê uma leve ênfase ao detalhe técnico e faça a pergunta com "
            "naturalidade."
        ) if self.pt else (
            "Sound like a friendly teammate sitting beside me. Warm and quietly upbeat, with a "
            "little lift on good news. Use a natural rhythm and gentle emphasis on the key "
            "technical detail."
        )
        for chunk in self.model.generate(
            text=text, voice="Serena", lang_code="portuguese" if self.pt else "english",
            instruct=style,
            stream=True, streaming_interval=0.32,
        ):
            if chunk.sample_rate != 24000:
                raise ValueError("unsupported sample rate")
            yield (np.asarray(chunk.audio).clip(-1, 1) * 32767).astype("<i2").tobytes()


def serve(engine):
    for line in sys.stdin.buffer:
        request = json.loads(line)
        text = request.get("text", "")
        pt = request.get("locale", "").lower().startswith("pt")
        changed = engine.load(pt)
        if text:
            for block in engine.generate(text):
                for offset in range(0, len(block), 3840):
                    frame = block[offset:offset + 3840]
                    stream.write(struct.pack(">I", len(frame)))
                    stream.write(frame)
                    stream.flush()
        elif changed:
            for _ in engine.generate("Olá." if pt else "Ready."):
                pass
        stream.write(bytes(4))
        stream.flush()


if __name__ == "__main__":
    try:
        serve({"pocket": Pocket, "qwen": Qwen}[sys.argv[1]]())
    except Exception as error:
        # Avoid printing exception messages which can include input text.
        print("Speech worker failed:", type(error).__name__, file=sys.stderr)
        sys.exit(1)
