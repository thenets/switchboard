# Manual checklist: remote machines

What to tap on the iPhone and what you should see (docs/machines.md,
docs/design/sessions.md §6d). Sample flags (Xcode scheme, or `SIMCTL_CHILD_…`
on a simulator): `SB_SAMPLE_MACHINES=1` shows four sample machines (lab online
with warnings and a fix, mini key refused, old-box host key changed, w2
connection lost) and two sessions on them, and makes every machine action
answer on the phone; `SB_OFFLINE=1` points the app at a dead address so
nothing reaches a server; `SB_ACCESS=1` opens the access page at launch.

The real run needs a server with the machines feature and a machine you can
SSH into. Use a test machine, never one that matters: the steps below add,
break and remove it.

## Access page
- [ ] Tap the logo. Under "Coding agents" there is a **Machines** row with a
      monitor glyph, a dashed + and a chevron.
- [ ] No machines: the row reads "This server only: add a machine". On a server
      without the machines feature: "This server has no remote machines set up",
      and no +.
- [ ] With machines: their names (or "4 machines"), then what needs a look
      ("w2: connection lost", "3 need a look").
- [ ] Tap the row: the Machines page grows out of it. ‹ shrinks it back.
- [ ] Tap the row's +: the page opens with the add sheet already up.

## Machines page
- [ ] Header: ‹, "Machines", + as glass circles. One card with a row per machine:
      a dark tile with the system's glyph (Linux rack, Apple logo for macOS), the
      name, and one line under it.
- [ ] Online: a small **green** dot on the tile, "Online · opencode · 2 warnings".
- [ ] Something needs you (trust, key refused, host key changed, unacknowledged
      warnings): a small **orange** dot. Nothing else on the page is orange.
- [ ] Lost machine: the whole row is half-transparent, "Connection lost · last
      heard 4 min ago", no red anywhere.
- [ ] Pull down: it reloads. Left open, states change by themselves within ~5 s.

## Add a machine (real)
- [ ] +: a sheet "New machine" with Cancel and a grey Next. Cancel and Next are
      white, not orange.
- [ ] If the server's `~/.ssh/config` names hosts, they are listed first
      ("lab — luiz@192.168.50.20"). Tapping one fills the form.
- [ ] Type a name with capitals or spaces: it turns lowercase with dashes. "this"
      says it's reserved; a taken name says so. Next lights only with a good name,
      host, port and user.
- [ ] Key: "Default key" with a note saying which file; "Custom key" shows a path
      field. A hardware key (`*_sk`) or one with a passphrase is refused by the
      server with its reason, in red, under the form.
- [ ] Next (a spinner while the server reads the host key): **Authorize the key**
      shows one line in a code block, Copy and Share, and "Add this line to
      `~/.ssh/authorized_keys` for <user> on <host>". Copy says "Copied" briefly;
      paste it on the machine.
- [ ] Next: **Trust the host key** shows the fingerprint and the W7 sentence.
      Compare it with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on the
      machine. The right button reads **Trust**.
- [ ] Trust: **Check** says "Connecting to <name>…", then a checklist: the system
      (e.g. "Linux arm64"), each agent found (version, logged in) or missing with
      one sentence and a docs link (no install command anywhere), and git.
- [ ] A missing agent's link opens its official docs page in the browser.
- [ ] If you didn't add the key yet: "doesn't accept the key yet", the key again,
      Check again. Add it, tap Check again: the checklist shows.
- [ ] Warnings show one sentence each with Got it; a fix (e.g. linger) shows the
      exact command in a code block with Copy.
- [ ] Next: **Folders** with one field ("~/work") and "+ Add a folder". A path
      that doesn't start with / or ~ turns the note red and Save grey; "~" alone
      only warns (W4). On a Mac, the note mentions Documents/Desktop/Downloads.
- [ ] Save: the sheet closes and the machine's page opens.
- [ ] Start again and Cancel after the first Next: it asks to keep or remove the
      half-added machine. Remove: it's gone from the list (and from
      `switchboard machines ls`).

## A machine's page
- [ ] State card: tile and dot, "Online · heard just now", user@host, system and
      sb-node version.
- [ ] **Warnings**: each sentence with **Got it**. Tap it: the pill goes away, the
      sentence stays, dimmed; the row's count on the list drops.
- [ ] **Needs you** (when the machine has a fix, e.g. linger off on Linux): the
      consequence in plain words, the exact command filled in for that machine
      and user, Copy, "Switchboard never runs it", **Check again**. Run it on the
      machine, tap Check again: the card goes away.
- [ ] **Agents**, **Folders**, **Connection** (host, port, user, key path, host
      key fingerprint) look right.
- [ ] Edit: change the folders, Save: back on the page with the new folders. The
      machine reconnects; its sessions stay up.

## Broken states (real)
- [ ] Remove the key from the machine's `authorized_keys`, tap Check again: the
      row reads "Key refused: add the key again" (orange dot); the page shows the
      key to paste again, with Copy and Share, and Check again.
- [ ] Regenerate the machine's host key (or point the name at another machine):
      "Host key changed: connection stopped". The page is a stop: the W8
      sentence, "Trusted" and "Now" fingerprints, **Trust the new key**, and no
      Check again. Trust the new key asks once more; confirm: it reconnects.
- [ ] Cut the machine's network while a session runs there: within ~15 s the row
      dims and reads "Connection lost · last heard …"; the session's row in the
      Sessions cover dims too and reads "<machine>: connection lost · last heard
      … · <folder>". Nothing says failed. Bring it back: both return to normal.

## Remove
- [ ] Online machine → Remove machine: "Also stop all sessions on <name> and
      uninstall Switchboard's layer there?" with Yes / No.
- [ ] No: back to the list, the machine is gone; its sessions keep running on the
      machine (check `ps` there).
- [ ] Yes: then "Keep the session logs on <name>, or delete them?" Keep logs:
      `~/.switchboard/sessions` stays on the machine, the binaries are gone.
      Delete logs: `~/.switchboard` is gone.
- [ ] Offline machine → Remove machine: "Can't reach <name>… Remove only its
      configuration from this server?" Remove configuration: it's gone from the
      list.
- [ ] Sessions that ran there stay in history with "machine removed · <folder>".

## New session and New channel sheets
- [ ] With machines set up, both sheets have a **Machine** row above Folder,
      "This server" by default. Without machines there is no row.
- [ ] The menu lists "This server" and each machine; a machine that isn't online
      shows its state ("w2 · reconnecting") and can't be picked.
- [ ] Pick a machine: the folder clears; the folder list is titled "Folder on
      <name>" and shows that machine's folders; the agent menu lists only the
      agents found there. A machine with none: "No agents on <name>" and the
      sheet's Start/Create stays grey.
- [ ] Start a session on a machine: it opens; in the Sessions cover its line
      reads "Working · <machine> · <folder>".
- [ ] Create a channel on a machine (pick a git repo there): it's created; its
      work runs on that machine.

## Branding
- [ ] No screen says "Claude" or "Anthropic" as Switchboard's name. (A harness's
      own name, as the server reports it, is shown as is in the Agents list.)
