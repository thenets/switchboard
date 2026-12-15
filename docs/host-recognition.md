# Host recognition for calls and dictation

**Access → Use host recognition** is off by default. Turn it on before a call
or dictation. It works independently of the reply voice. English and Portuguese
use the selected speech language. Other languages keep Apple recognition.

Apple Speech supplies the live words, pause detection and interruption cues.
It runs on the iPhone when supported and may use Apple services otherwise.
The host gets audio only for completed turns with an Apple transcript.
Discarding a recording before finalization drops its clip. Stopping after
submission cannot recall bytes already sent.

When host capture, the request or transcript validation fails, the app
shows a notice and keeps the iPhone transcript. If the Bluetooth microphone
starts silent, calls and dictation can retry on the iPhone microphone.
Repeat the missing words after the prompt. Empty dictation reports an
error and leaves the draft unsent.

## Set up on Apple Silicon

Run `tools/asr/install` with uv available. Setup downloads an isolated Python
runtime and the pinned MLX Whisper Large v3 Turbo weights (about 1.6 GB).
Set `SWITCHBOARD_ASR_WORKER` in the server environment to the absolute
launcher path printed by the installer, normally
`$HOME/.local/share/switchboard-asr/run` with the home directory expanded.
Restart the service. When reinstalling the service, export this variable and
any existing `SWITCHBOARD_TTS_WORKER` in the install shell.

At runtime a persistent worker uses cached files offline. The iPhone sends
an empty warm-up request at the start of a listen. After a restart the first
utterance may use Apple while the worker loads. The decoder gets a short
technical glossary plus the highest-ranked [project terms](vocab.md) that
fit its prompt. This biases spelling without rewriting every similar word.

## Check the result

Dictate “Check the Switchboard API and run the TypeScript tests on GitHub.”
Stop dictation to see the final draft. In Portuguese try “Confira os logs
do Docker e rode os testes da API no GitHub.” Check the phone's diagnostics
on the host with `switchboard diag --since 5m | grep 'asr.host_'`.
The new events report success or fallback without including clip contents.
Existing message, transcript and cleanup behavior still applies.

The owner-only `POST /asr` endpoint uses the paired HTTPS connection.
JSON carries `locale` (en-US or pt-BR), `hints` and `pcm` (base64, 16 kHz
mono signed little-endian 16-bit audio). The worker receives one JSON line
and replies with a JSON object containing `text`. Audio stays in memory.
An unavailable or busy worker, a request timeout (three seconds), an
unusable result, a format change or more than 60 seconds of capture keeps
the Apple transcript. A stopped call discards pending results.

## Project names and corrections

The phone adds the destination to the transcription request using the same
session or channel ID as the vocabulary lookup. A plan also carries its own
ID. The server checks the last three matching turns from the past ten
minutes for known names. Only names are passed to the offline decoder.
The project's own name, recent mentions and confirmed corrections take
priority over the rest of the ranked vocabulary.

After decoding, the host checks active [saved corrections](vocab.md#learning-from-corrections)
and then compares short phrases with recent names by spelling and sound.
Corrections learned from an edited draft or a spoken “I said …, not …”
persist in the existing project dictionary. Inferred pronunciation matches
do not create new dictionary entries.

For example, after the agent mentions DedOTP, “give me a summary of that OTP”
can become “give me a summary of DedOTP.” This ambiguous match needs a
project cue as well as a recent mention or the matching destination.
“Enter that OTP in the app” stays unchanged. No audio is needed to learn
an edited spelling. The code uses text comparisons, so this is not acoustic
training on the speaker's voice.
