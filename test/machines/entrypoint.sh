#!/bin/sh
# SB_USER: the SSH user (dev or root). SB_PUBKEY: the one key it accepts.
# SB_HARNESS=1: put the fake harness on PATH. Idempotent: a restarted
# container runs it again.
set -e
user=${SB_USER:-dev}
if [ "$user" = root ]; then
  home=/root
  # root: sudo without a password works (W2), as for any root.
else
  home=/home/$user
  id "$user" >/dev/null 2>&1 || useradd -m -s /bin/bash "$user"
  # No password, but not locked: with UsePAM off, sshd turns away a locked
  # account ("!" in shadow) even for a key.
  usermod -p '*' "$user"
fi
mkdir -p "$home/.ssh" "$home/work"
printf '%s\n' "$SB_PUBKEY" > "$home/.ssh/authorized_keys"
chmod 700 "$home/.ssh"; chmod 600 "$home/.ssh/authorized_keys"
if [ "${SB_HARNESS:-0}" = 1 ]; then
  install -m 755 /opt/sb/fake-agent /usr/local/bin/fake-agent
else
  rm -f /usr/local/bin/fake-agent
fi
# A project to work in: a git repo with one commit.
if [ ! -d "$home/work/api/.git" ]; then
  mkdir -p "$home/work/api" "$home/work/notes"
  cd "$home/work/api"
  git init -q -b main
  git -c user.name=t -c user.email=t@t commit -q --allow-empty -m first
  printf 'readme\n' > README && git add README && git -c user.name=t -c user.email=t@t commit -q -m readme
  cd /
fi
chown -R "$user" "$home"
[ -f /etc/ssh/ssh_host_ed25519_key ] || ssh-keygen -A
exec /usr/sbin/sshd -D -e
