# Host speech for voice calls

The paired host can read English and Brazilian Portuguese replies aloud. The iPhone handles live recognition, audio routing, interruption and local speech. Host synthesis is optional and independent of [host recognition](host-recognition.md). The first call after installation can use Apple speech while the model warms up.

## Listen on the Mac

From the repository root, with Go and uv installed, run the following commands. Setup downloads Python dependencies and model weights and synthesizes a short warm-up in each language. Allow several GB of disk space. Runtime synthesis uses locally cached models.

```sh
tools/tts/install pocket
# Optional second voice on Apple Silicon
tools/tts/install qwen
go run ./cmd/tts-preview
```

Open [the local preview](http://127.0.0.1:8766). Select a language and a voice, enter a reply and press **Speak**. Press **Stop** during playback and try another reply. The timing measures the browser's first received audio, including cold startup and queueing. Quit the foreground preview with Control-C. It listens on loopback only and does not use a Switchboard account. To select a different port, pass `-port 8767`. If installing under a custom `SWITCHBOARD_TTS_DIR`, pass that directory to the preview with `-dir`.

Pocket TTS runs on the CPU and uses Anna in both languages. Qwen uses Serena with a friendly, upbeat delivery in both languages. The local iPhone fallback prefers an installed female voice for the selected region. The included Qwen3-TTS 1.7B CustomVoice adapter uses MLX on Apple Silicon. The service and pipe protocol also build on Linux. Linux model inference still needs platform validation.

## Use in a Switchboard call

Build the updated server and iOS app from the same checkout. Set `SWITCHBOARD_TTS_WORKER` to the installed executable for the server process. For example, a foreground server on a Mac that is not already running Switchboard can use the following commands.

```sh
go build -o bin/switchboard ./cmd/switchboard
SWITCHBOARD_TTS_WORKER="$HOME/.local/share/switchboard-tts/pocket/run" bin/switchboard serve --lan
```

Use `qwen/run` in place of `pocket/run` for Serena on Apple Silicon. A managed service needs the variable in its own environment. Do not start two servers on the same state directory. For a physical iPhone follow the [source installation instructions](../README.md) and pair as usual. Enable **Use host voice for calls** on **Access**, below **Your server**, then start a new voice conversation. The toggle only affects calls. Turn it off and start another call to restore the Apple voice.

Bluetooth playback begins with the first buffer. The phone schedules about 1.5 seconds of audio ahead so delayed playback callbacks do not starve the player. Stopping speech discards the queued audio immediately. Diagnostic event `tts.host_queue` reports scheduled audio duration (`audio_ms`), elapsed playback time (`elapsed_ms`), peak queued duration (`peak_ms`), and how often the queue emptied before the stream ended (`empty`). On an uninterrupted reply, a large gap between elapsed and audio duration can indicate stuttering.

Check with a short build update, an HTTP error code, a Portuguese sentence and an interruption. Run `switchboard diag --since 10m | grep 'tts[.]'` to see which path each reply took. The iPhone logs `tts.host_first_frame` when it schedules the first buffer and `tts.host_played` on the first playback completion. `tts.iphone` records the local voice and whether it was selected by preference or fallback. A `tts.host_first_audio_timeout` means no frame was scheduled within five seconds. A stream error (`tts.host_stream_failed`) before playback allows immediate fallback. The app requests warm-up before microphone permissions and audio routing. Listening starts independently. Look for `tts.host_prewarm_start` and then `tts.host_ready` with the elapsed milliseconds. A legacy host can only acknowledge the request (`tts.host_prewarm_requested`). The app also warms the replacement after an interruption can retire the worker. With the worker disabled or the host slow, expect an Apple voice for that reply. When a stream fails after playback has begun, the text stays in chat and the sentence is not repeated automatically.

## Extension points

- The main agent already supplies spoken text separately from the visible reply. Only the words scheduled for playback are submitted. The host applies the small deterministic glossary in `internal/tts/prepare.go` to the speech copy. It does not parse or execute code.
- An owner sends JSON to `POST /tts` on the paired HTTPS connection. The request has `text` and `locale` (`en-US` or `pt-BR`). Empty text requests warm-up and returns 204 immediately by default. With `X-Switchboard-Warmup: wait`, the host replies with 204 and `X-Switchboard-Warmup: ready` once the model has synthesized its silent warm-up. A busy worker returns 429 so the phone can retry, and failure returns 502. Audio is not stored in the event stream.
- The optional local executable reads one JSON request per line and writes only framed PCM to stdout. Each frame starts with a four-byte big-endian size followed by that many bytes of signed little-endian mono PCM at 24 kHz. The maximum is 32,768 bytes per frame. A zero-length frame ends the reply. Prewarming returns only the zero frame. On error the worker exits without a terminator.
- The host reuses the process between turns and limits concurrency. Cancelling an active synthesis can terminate the process. The next request restarts it. Treat the executable as trusted local code and configure its absolute path on the host only.

Run `go test ./internal/tts ./internal/server -run 'Test(TTS|PrepareTechnical)'` and the iOS HostSpeechFrameTests, HostSpeechPlaybackTests, CallFailureTests, BargeInTests and AudioRouteTests after protocol changes.
