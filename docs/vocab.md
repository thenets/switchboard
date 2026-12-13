# The recognizer's word list (TN-487)

The iPhone's speech recognition mishears programming terms and project
names: "tail scale" for Tailscale, "for jail" for Forgejo, "pie" for Pi.
Apple's recognizer takes hints (`contextualStrings` on the recognition
request), and they help for about the top hundred words. So the server
builds, for each project, a ranked list of the words that matter there, on
its own, and the phone gives it to the recognizer at each listen. Nobody
keeps a list by hand.

On top of the hints, every fix (a word heard wrong and what was meant) is
saved as a pair, and the server swaps a known mishearing in a transcript
before it is sent, even when the recognizer still gets it wrong.

**Privacy.** The list, the history and the pairs stay on Luiz's server
and phone. Nothing here calls an outside service: code words are read from
the folders on the machine, speech words from the messages the server
already has. (The voice cleanup, docs/voice-cleanup.md, is what talks to
Haiku; it now also sees the list as part of its glossary, nothing more.)

## What runs where

| Piece | Where | File |
|---|---|---|
| Code words: names in the project's folder | **server**, on the machine the folder is on (this Mac); remote machines skipped for now | `internal/vocab/code.go` |
| Speech history, decay, pairs | **server**, `<state>/vocab.json` | `internal/vocab/store.go` |
| Ranking (25 % code, 75 % speech, spillover) | **server** | `internal/vocab/rank.go` |
| Rebuild on change, debounced, the `vocab` event, `GET /vocab` | **server** | `internal/server/vocab.go`, `internal/vocab/debounce.go` |
| The swap before sending | **server**, on the transcript text | `internal/vocab/swap.go`, `SendSpoken`, `SendChannelSpoken` |
| `heard_as(heard, meant)` | **main session**, through its outbox | `containers/main/main.mjs` |
| Cache per project, hints at each listen | **phone** | `ios/Sources/Vocab.swift`, `MicEar`, `Voice` |

## Projects

A project is what a message is about, found from where it goes:

- a message to the **main session**: the project `main` (he talks to it
  about all of them);
- to a **channel**, or a channel's session: the channel's folder
  (`Channel.Repo`), so two channels on one repo share a list;
- to a **worker** of its own: its folder (`Session.Dir`), with the
  machine's name in front when it is remote (`w2:/home/luiz/site`).

The phone asks by target (`GET /vocab?session=ID` or `?channel=ID`) and
the server maps it; the answer names the project, which is what the
`vocab` event carries.

## Code words (25 % of the slots)

Read from the project's folder (for a channel: its clone, where the work
and the recent changes are) by `vocab.ExtractCode`, **cheap and bounded**:

- a walk of the folder, never following links, skipping hidden folders,
  dependencies and builds (`node_modules`, `vendor`, `build`, `dist`,
  `target`, `DerivedData`, `Pods`, …) and tests (`Tests`, `testdata`,
  `*_test.go`, `*.spec.ts`, …); at most 3000 files, 8 levels deep;
- folder and file names;
- declarations (`func`, `type`, `class`, `struct`, `enum`, `protocol`,
  `interface`, `def`, `fn`, …, one pattern for all languages) from the
  first 64 KiB of at most 400 source files, recently changed ones first;
  framework hooks and test helpers (`setUp`, `Test…`, `fake…`) left out;
- how often each declared name is used in the files read (how often a
  name "appears");
- dependencies from the manifests at the top: `package.json`, `go.mod`
  (direct requires), `Cargo.toml`, `requirements.txt`, `pyproject.toml`,
  `Package.swift`, `Gemfile`, `Podfile`;
- **all of it within 2 s**; what was found by then counts. Measured on
  this repo: 0.22 s for 2192 candidates; `dist`: 0.04 s.

Scores: the project's own folder name 40; a top folder 3, a deeper one 1;
a file 1; a declaration 1, plus 0.25 per use (at most 40 uses); a
dependency 4. A name in or of a file changed lately (git: uncommitted, or
committed on HEAD in the last 14 days, read through `safeGitDir` like
`GET /files/recent`) counts **3×**. An all-lower-case name ("logf", "http") counts
half: it says less than "CallAudio".

Channel names count too: the project's own channel 30, every other
channel 5. The **main** project has no folder: its code words are the
channel names (30), the fixed terms of the cleanup's glossary and the
agents' names (10), the live workers' names, and the top 8 code words of
each project (a tenth of their score), read for up to 5 projects per
rebuild that have none cached yet.

Code words are cached per project for 10 minutes; creating, renaming,
archiving or re-opening a channel reads its folder again at the next
rebuild.

**Remote machines** are skipped: their node (`sb-node`) has no way to list
files yet, and running a walk over SSH on every turn isn't cheap. A
remote project still gets its channel names and its folder's name. When
the node learns to list a folder, `codeWords` is the one place to call it.

### How identifiers are split

`vocab.IdentifierForms`:

- **CamelCase and mixedCase stay whole**: "CallAudio", "SwiftUI",
  "contextualStrings". Hinted, the recognizer writes "CallAudio" as one
  word when Luiz says "call audio", which is what he means in a project
  where `CallAudio` exists; the parts alone ("call", "audio") are words it
  knows already.
- **snake_case, kebab-case and dotted names split into parts**, and each
  part is judged alone: `wait_for_result` gives nothing (every part is
  common), `anthropic-sdk-go` gives "anthropic" and "sdk".
- A **plain word** stays ("tmux"), unless it is a common word or in the
  system dictionary (below). Pure numbers, parts under 3 letters and
  names over 40 are dropped. A long ALL-CAPS part is lower-cased.

Spoken forms ("call audio" for `CallAudio`) are not swapped automatically:
"call audio" can be plain English. The hint biases the recognizer toward
the compound, and a real mishearing becomes a pair once it is fixed once
(below).

### Common and dictionary words

A hint for a word the recognizer already knows helps nothing and takes a
slot. Two filters:

- a built-in list of common English, Portuguese and programming words
  (`internal/vocab/common.go`): never on the list, and a single common
  word is never swapped (a pair "code → Claude" would rewrite every
  "code");
- the system's word list, `/usr/share/dict/words` (macOS has it; many
  Linux systems do), lower-case entries only, with plural and verb endings
  taken off: a plain dictionary word ("sessions", "flush", "worker") takes
  no slot, unless something says it is a name: a capital mid-sentence
  ("ask Vita"), a capital inside it ("CallAudio"), a fix, or being the
  project's own folder or a channel's name. Without the file, only the
  built-in list applies.

## Speech words (75 % of the slots)

Every message Luiz sends from his phone or the CLI counts: spoken (the
text as it went out, after the swap and the cleanup) and typed. Each
interesting word (not common, not a plain dictionary word, at least 3
letters unless it has a capital mid-sentence, like "Pi") gets **one use**.
A word's capital is kept when he or the recognizer chose it ("Tailscale"
over "tailscale"), not when it only starts a sentence.

**Decay: a one-week half-life.** A word's score is kept with the time it
was last set; as of now it is `score × 2^(−age / 7 days)`, and a new use
adds 1 to that. So a word used heavily yesterday ranks high, and one said
once and unused for about four weeks falls under **0.05**, the least a
speech word needs for a slot. Retention forgets a word under 0.01.

Boosts, on the same score and decaying the same way:

| What | Adds | Why |
|---|---|---|
| a use | 1 | |
| a **typed** word that is not on the current list | **8** | typing it means voice probably failed on it |
| a **corrected** word (the meant side of any fix) | **20** | stays near the top for weeks |
| a word the voice cleanup put in | 10 | Haiku's guess: a boost, never a pair |

The main session's own messages to workers and channels teach nothing; nor
do schedules or event triggers.

## Ranking

`vocab.Rank(speech, code, 100, 0.25)`:

1. 25 slots for code words, 75 for speech words, each side highest score
   first (ties by text). The shares are slots, not weights: a code word
   with a huge score never takes a speech slot.
2. **Spillover**: a side with too few candidates leaves its empty slots to
   the other. A new project with no speech history gets 100 code words; a
   remote one with no code gets 100 speech words.
3. A word on both sides counts once, as speech.

The list is speech words first, then code words. Tested in
`internal/vocab/vocab_test.go` (`TestRankOrder`, `TestRankSplit`,
`TestRankSpillover`, `TestRankDedup`, `TestDecay` on a fake clock).

## Where it lives

`<state>/vocab.json` (`~/.local/state/switchboard/vocab.json`), 0600,
written with `fsutil.WriteStateFile` (atomic, last good copy kept),
`"schema": 1`; a newer schema is refused. Per project: its words (text,
score, when set), its pairs, when it was last used. It is history, like
events: rebuilt by use, so backups leave it out.

Retention, at every save: words decayed under 0.01 are dropped; at most
1500 words per project (the highest kept) and 200 pairs (the newest); a
pair unused for 180 days and a project unused for 90 days are forgotten.
It is saved after each rebuild and when the server stops.

## The push

Event-driven, never on a timer. A rebuild is scheduled for a project when:

- a turn finishes (`task.done`, `task.failed`, `task.lost` of its task);
- a channel is created, renamed, archived, re-opened or deleted (its
  project, its code read again, and `main`);
- a message is typed, a fix is saved, a pair is forgotten;
- the phone asks for a list it already has (it moved to that project).

Rebuilds are **debounced 3 s** per project (`VocabDebounce`,
`vocab.Debouncer`): a burst of changes (a channel created and its first
turn) gives one rebuild, 3 s after the last. One rebuild runs at a time.
When the ranked list differs from the last one, its version goes up and
the server emits **`vocab`** (text: the project; `session` the main
session for `main`; `channel` the channel for a channel's repo;
`data.version`, `data.words`). The main role never gets it.

`GET /vocab?session=ID|channel=ID|project=KEY` (owner) returns the list:
`{project, version, words, built, pairs}`. A project's first list is built
during that request (the code walk's 2 s budget at worst); after that the
cached list comes back at once and a rebuild is scheduled.

## On the phone

`VocabCache` (`ios/Sources/Vocab.swift`) keeps the last list per target
(the main session, a session, a channel) in `UserDefaults`, so it survives
a restart.

- **A listen never waits.** `beginListen(target)` returns the cached words
  at once (none, the first time) and starts a download in the background
  (one at a time per target). The words go on the recognition request as
  `contextualStrings`, at most 100.
- **The new list takes effect at the next listen**, never mid-sentence:
  the words are read once when the request is made, and a download
  replaces only the cache.
- In a voice conversation, `MicEar` reads them at every listen (each turn
  is a new request); the server's `vocab` event on the call's stream
  starts a download for every target cached under that project. Dictation
  (`Composer`, the old session screen) reads them when the mic starts,
  for the composer's channel, session or the main session.
- A failed download keeps the cached list.

So listening uses a list one or two turns old at worst: a turn's own
words reach the list after that turn finishes (debounce, rebuild, event,
download), in time for the turn after.

Diag: `vocab.listen` (target, words, version), `vocab.updated`,
`vocab.fetch_failed`; `asr.start` and `dict.start` carry `hints`.

## Learning from corrections

Each fix saves a **pair (heard, meant)** for the project and boosts the
meant words by 20. By trust, highest first:

1. **The machine figures it out** (`heard_as`). The main session has a
   tool `heard_as(heard, meant)`: when a [voice] message has a name or
   term the transcript clearly got wrong and it is sure what Luiz meant
   (from the context, the projects' names, or the `[as heard: …]` line),
   it calls it once and carries on; it says nothing and doesn't end the
   turn. The tool appends `{"heard_as": {"heard", "meant"}}` to its
   outbox, like `wait_for_result`; the server saves the pair under the
   main session's project. Swapped from the next message on.
2. **Typing.** A message Luiz types (no `voice`) teaches its words, and
   every word not on the current list gets the typed boost (8). When it
   is short (at most three words after an optional "I meant", "*", "no,")
   and comes within 3 minutes of a voice message to the same project, and
   one to three words of that transcript sound like it (`vocab.Similar` ≥
   0.5: spelling or a rough sound key, without spaces or case, so "tail
   scale" and "Tailscale" are 1), the pair is saved as a **guess**: it is
   swapped only once the same guess was seen twice.
3. **Edits and spoken corrections.** The composer sends `heard`, the
   dictated draft as recognised, when Luiz fixed it by hand before
   sending; the server aligns the two (word-level LCS) and each replaced
   run of 1–3 words by 1–3 words that sound alike (≥ 0.5) is a pair. A
   spoken correction, "no, I said Tailscale" / "I said opencode, not open
   code" / "não, eu disse …", within 3 minutes of the previous voice
   message, is a pair too ("not X" names the heard side; otherwise it is
   guessed from that message as for typing). These are swapped at once.

Luiz can also add or drop a pair: `switchboard vocab fix --project P
"tail scale => Tailscale"`, `switchboard vocab forget --project P tail
scale` (`POST`/`DELETE /vocab/fixes`, owner). A pair from a less trusted
source never replaces one from a more trusted source.

**Guards** (`vocab.PairOK`): each side 1–4 words and at most 60
characters, the two sides different, and a single heard word never a
common one.

## The swap

`vocab.Swap`, in `SendSpoken`/`SendConversation`/`SendInterrupting` and
`SendChannelSpoken`, **before** the voice cleanup (which then sees fewer
mistakes), on the transcript text:

- whole words only: "pie" is swapped in "ask pie" and "pie-chart", never
  in "pies" or "pied" (word edges are letters and digits);
- **any case** on the heard side ("Tail Scale", "TAIL   SCALE", any run
  of spaces between heard words); the meant side is written as saved
  ("Tailscale"), since its spelling is the point;
- **never inside code**: `inline code` and ``` fenced blocks are left as
  they are (an unclosed one runs to the end);
- one pass: a swapped-in word is never swapped again, and where pairs
  overlap the longer heard phrase wins.

Only spoken text is swapped: what Luiz types is what he means. The task
keeps the transcript as heard (`raw`), so the agent still gets `[as
heard: …]` and the main session can see what was swapped.

## Tests

- `internal/vocab/vocab_test.go`: ranking, the 25/75 split, spillover
  and dedup; decay on a fake clock (a week halves, yesterday beats a
  month ago, a month unused falls off, retention forgets it); which words
  count; the typed boost; pairs, trust and guards; the swap (word edges,
  case, partial words, code spans and fences, overlaps, no chains);
  typed, spoken and edit fixes; similarity; identifier splitting; the
  dictionary filter (a fixed dictionary, so results don't depend on the
  machine); code extraction (skips, recent files, uses, dependencies);
  the debouncer with fake timers and with real time; save and load.
- `internal/server/vocab_test.go`: project keys; a first list (code words,
  channel names; the main session's); `heard_as` through the outbox and
  the swap on the next turn, typed text never swapped; typing over HTTP
  (boost, the guessed pair active after two); edits over the channel API
  and spoken corrections; the push debounced into one event per project,
  nothing for an unchanged list, a new version for a change, none for the
  main role; the history across a restart; owner only.
- `ios/Tests/VocabTests.swift`: the first listen doesn't wait for the
  download; a listen keeps its list and the new one comes at the next
  listen; a failed download keeps the cache and downloads don't pile up;
  the cache survives a restart; the `vocab` event refreshes only its
  project; at most 100 words.

## What needs the phone

- Whether the hints help: say "Tailscale", "Forgejo", "opencode", a
  project's class names, before and after their list is built
  (`switchboard vocab --session <main>` shows it), on-device recognition.
  Speech recognition doesn't run in the Simulator.
- `contextualStrings` with 100 entries on an on-device request: Apple
  documents no hard limit; watch `asr.start`'s `hints` and the time to the
  first partial in diag.
- A fix by the main session reaching the next turn: say a misheard name,
  check `switchboard vocab` for the pair, say it again.
