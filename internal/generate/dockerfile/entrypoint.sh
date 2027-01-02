#!/bin/bash
# ============================================================
# docker-entrypoint.sh — host-independent UID/GID remap + image sync
# ============================================================
# The image is built with a FIXED uid/gid (1000:1000) for the container
# user, so the generated .devcontainer/ is host-independent and can be
# committed. At container start this script runs as root, remaps that user
# to match the host owner of the bind-mounted workspace, drops privileges,
# and re-execs itself as that user (linuxserver.io PUID/PGID pattern).
#
# Target uid/gid resolution order:
#   1. HOST_UID / HOST_GID environment variables (explicit override).
#   2. Owner of $COCOON_WORKSPACE — on a Linux host this is the developer.
# When neither resolves, the build-time fixed id is kept (no remap).
# ============================================================
set -eu

COCOON_USER="${COCOON_USER:-developer}"
COCOON_WORKSPACE="${COCOON_WORKSPACE:-/home/${COCOON_USER}/workspace}"
shopt -s nullglob dotglob

# mounts_under DIR sets mps to each mount point strictly under DIR, relative
# to it; it fails when /proc/self/mountinfo cannot be read. The kernel
# escapes only space, tab, newline and backslash, as \ooo (printf %b would
# misread \0401). Tests stub cat to feed a fake mountinfo.
mounts_under() {
  local info f mp
  mps=()
  info="$(cat /proc/self/mountinfo)" || return 1
  while read -r -a f; do
    mp="${f[4]-}"
    mp="${mp//\\040/ }"
    mp="${mp//\\011/$'\t'}"
    mp="${mp//\\012/$'\n'}"
    mp="${mp//\\134/\\}"
    case "$mp" in "$1"/*) mps+=("${mp#"$1"/}") ;; esac
  done <<<"$info"
}

# Non-root re-entry: reached after setpriv re-execs this script as the
# target user. A named volume hides the image's files once it is not empty,
# so copy each ~/.image-sync snapshot into its volume when the volume's stamp
# differs from the image's (once per image build), then run CMD.
# A failed copy warns instead of exiting: a container that never starts
# cannot be entered to fix the cause. The stamp is then left stale so the
# next start retries.
# Mounts below a volume (a bind mount, another volume, a single file) are
# left out of the copy, so it never writes into them; the stamp still lands.
# LIMIT: files the old image had and the new one dropped stay in the volume
# (they cannot be told apart from the user's files). Clean the volume if they
# get in the way.
# LIMIT: a command exec'd into the container while the copy runs can see a
# half-written file. The copy runs once per build.
# LIMIT: a container started as the user (compose user:, docker run --user)
# skips the root path, so su - and sudo -i get no saved environment, and with
# password sudo no password is set, so sudo refuses.
if [ "$(id -u)" -ne 0 ]; then
  for stamp_file in "$HOME"/.image-sync/stamps/*; do
    key="${stamp_file##*/}"
    name="${key//+//}"
    dst="$HOME/$name"
    want="" have=""
    read -r want <"$stamp_file" || true
    if [ -f "$dst/.cocoon-image-stamp" ]; then
      read -r have <"$dst/.cocoon-image-stamp" || true
    fi
    if [ "$want" = "$have" ]; then
      continue
    fi
    # tar replaces a symlink in the volume instead of writing through it to
    # the link's target, and keeps the modes of files only the user may read.
    # The snapshot keeps the build machine's mtimes; where this clock is behind
    # it, tar would warn once per file that the time is in the future.
    if mounts_under "$dst" &&
      mkdir -p "$dst" &&
      tar -C "$dst" --no-same-owner --no-wildcards --warning=no-timestamp \
        "${mps[@]/#/--exclude=./}" \
        -xpf "$HOME/.image-sync/files/$key.tar" &&
      printf '%s\n' "$want" >"$dst/.cocoon-image-stamp"; then
      :
    else
      echo "docker-entrypoint.sh: could not refresh ~/$name from the image, so it keeps an older image's files." \
        "Fix the error above and restart the container; if it still fails, run .devcontainer/manage.sh clean volumes" \
        "(this deletes the data in this project's volumes)." >&2
    fi
  done
  exec "$@"
fi

# --- root path: resolve target uid/gid -------------------------------------
user_home="$(getent passwd "$COCOON_USER" | cut -d: -f6)"
: "${user_home:=/home/${COCOON_USER}}"
cur_uid="$(id -u "$COCOON_USER")"
cur_gid="$(id -g "$COCOON_USER")"

target_uid="${HOST_UID:-}"
target_gid="${HOST_GID:-}"
if [ -z "$target_uid" ] && [ -d "$COCOON_WORKSPACE" ]; then
  target_uid="$(stat -c '%u' "$COCOON_WORKSPACE" 2>/dev/null || true)"
fi
if [ -z "$target_gid" ] && [ -d "$COCOON_WORKSPACE" ]; then
  target_gid="$(stat -c '%g' "$COCOON_WORKSPACE" 2>/dev/null || true)"
fi
: "${target_uid:=$cur_uid}"
: "${target_gid:=$cur_gid}"

# Rootless Docker / macOS Docker Desktop present the workspace as root-owned
# (or already mapped). Remapping the user to uid 0 would alias it to root,
# so skip the remap entirely in that case.
if [ "$target_uid" = "0" ] || [ "$target_gid" = "0" ]; then
  target_uid="$cur_uid"
  target_gid="$cur_gid"
fi

# Apply the remap (no-op guarded). -o allows a non-unique id: the host
# uid/gid may collide with an account baked into the base image.
if [ "$target_gid" != "$cur_gid" ]; then
  groupmod -o -g "$target_gid" "$COCOON_USER"
fi
if [ "$target_uid" != "$cur_uid" ]; then
  usermod -o -u "$target_uid" "$COCOON_USER"
fi

# The hash of the sudo password, one for every project of the host's user.
sudo_secret=/run/secrets/sudo_password

# is_hash reports whether $1 is one bcrypt hash. manage.sh takes the same file;
# what is not a hash never reaches chpasswd.
is_hash() {
  local LC_ALL=C # another locale's [A-Za-z] can hold more letters
  # shellcheck disable=SC2016 # a regular expression, not an expansion
  local re='^\$2[aby]\$[0-9]{2}\$[./A-Za-z0-9]{53}$'
  [[ "$1" =~ $re ]]
}

# secret_seen_at prints the mount point, if any, through which the user could
# replace the file behind $sudo_secret: one of the same file system whose root
# is that file or a directory above it. It fails when mountinfo cannot be read.
# Fields: 2 is the device, 3 the root in that file system, 4 the mount point.
secret_seen_at() {
  local info f top dev="" root=""
  info="$(cat /proc/self/mountinfo)" || return 1
  while read -r -a f; do
    if [ "${f[4]-}" = "$sudo_secret" ]; then dev="${f[2]}" root="${f[3]}"; fi
  done <<<"$info"
  [ -n "$root" ] || return 0
  while read -r -a f; do
    if [ "${f[2]-}" != "$dev" ] || [ "${f[4]}" = "$sudo_secret" ]; then continue; fi
    top="${f[3]%/}" # "/" becomes ""; bash misreads the expansion inside the pattern
    case "$root" in
      "$top" | "$top"/*)
        printf '%s\n' "${f[4]}"
        return 0
        ;;
    esac
  done <<<"$info"
}

# [container.sudo] mode = "password": the image has no password, so set it at
# each start. Lock the account first: a restarted container still has the
# password of the start before, which must not outlive a file that is no longer
# usable. A failure warns instead of exiting: sudo refuses, and the container
# can still be entered to fix the cause.
if [ "${COCOON_SUDO:-}" = password ]; then
  if ! usermod -p '!' "$COCOON_USER"; then
    echo "docker-entrypoint.sh: could not clear the previous sudo password, so sudo may still accept it." \
      "Fix the error above and restart the container." >&2
  fi
  if [ ! -f "$sudo_secret" ] || [ ! -r "$sudo_secret" ] || ! sudo_hash="$(<"$sudo_secret")"; then
    echo "docker-entrypoint.sh: cannot read the sudo password file, so sudo refuses every password." \
      "Run 'cocoon sudo-password' on the host, and do not drop DAC_OVERRIDE" \
      "([container.capabilities]): without it root cannot read your file. Then recreate the container." >&2
  elif ! is_hash "$sudo_hash"; then
    echo "docker-entrypoint.sh: the sudo password file does not hold the hash of a password, so sudo refuses every password." \
      "Run 'cocoon sudo-password' on the host and restart the container." >&2
  elif ! seen_at="$(secret_seen_at)"; then
    echo "docker-entrypoint.sh: could not read this container's mounts to check that the sudo password file is out of reach," \
      "so sudo refuses every password. Fix the error above and restart the container." >&2
  elif [ -n "$seen_at" ]; then
    echo "docker-entrypoint.sh: the sudo password file on the host is also in reach through $seen_at, where code in this" \
      "container could replace it, so sudo refuses every password. Do not mount a directory that holds ~/.cocoon" \
      "(mount_root, [[mounts]]): run 'cocoon gen' on the host, which names the setting, and recreate the container." >&2
  elif ! printf '%s:%s\n' "$COCOON_USER" "$sudo_hash" | chpasswd -e; then
    echo "docker-entrypoint.sh: could not set the sudo password, so sudo refuses every password." \
      "Fix the error above and restart the container." >&2
  fi
  unset sudo_hash seen_at
fi

# su - and sudo -i start the user's login shell from a clean environment;
# /etc/profile.d/cocoon-env.sh (zsh: zprofile) sets what this
# saves: the container's environment as docker exec sees it, read with a
# redirect so it is this shell's own. PATH has its own file and the rest left
# out describe the session. The file holds [env] secrets, so only the user
# may read it, as it may read its own processes' environment. The dir stays
# root's and is emptied at each start, so nothing the user left in it steers
# root's writes. Compose mounts a tmpfs here so the secrets never reach disk.
write_login_env() (
  umask 077
  dir=/run/cocoon
  owner="$target_uid:$target_gid"
  mkdir -p "$dir" && chown -h 0:0 "$dir" && chmod 0711 "$dir" &&
    rm -rf -- "${dir:?}"/* || exit
  tmp="$(mktemp "$dir/.login-env.sh.XXXXXX")" || exit
  trap 'rm -f "$tmp"' EXIT
  q="'"
  while IFS= read -r -d '' kv; do
    n="${kv%%=*}"
    v="${kv#*=}"
    [[ $n =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || continue
    case "$n" in PATH | HOME | USER | LOGNAME | SHELL | PWD | OLDPWD | SHLVL | TERM | MAIL | _) continue ;; esac
    sv="$q${v//$q/$q\\$q$q}$q"
    # A name the login shell owns (zsh's UID or PPID, bash's SHELLOPTS) would
    # stop zsh reading the file, so each line tries it in a subshell first.
    # LIMIT: one fork per variable at each login; with hundreds of variables
    # login slows down. Rework (a name list, say) if that gets reported.
    printf '(export %s=%s) 2>/dev/null && export %s=%s\n' "$n" "$sv" "$n" "$sv" || exit
  done </proc/self/environ >"$tmp" &&
    chown -h "$owner" "$tmp" &&
    mv -fT "$tmp" "$dir/login-env.sh"
)
if ! write_login_env; then
  echo "docker-entrypoint.sh: could not save the container's environment for login shells; su - and sudo -i start without it." >&2
fi

# Re-assert ownership of the home subtree so named-volume mountpoints
# (~/.local, ~/.cocoon, plugin volumes — created root-owned by Docker) and
# image-baked dotfiles are writable. Bind-mounted paths ($COCOON_BIND_PATHS)
# are pruned: chowning a bind mount rewrites ownership on the host and is
# slow on large trees. ~/.image-sync is pruned too: it stays root-owned (the
# usermod above skips it for that reason), and chowning it would copy every
# snapshot into the container's writable layer.
if [ "$target_uid" != "$cur_uid" ] || [ "$target_gid" != "$cur_gid" ]; then
  prune=(-path "$user_home/.image-sync" -prune -o)
  IFS=':' read -ra _paths <<<"${COCOON_BIND_PATHS:-$COCOON_WORKSPACE}"
  for p in "${_paths[@]}"; do
    if [ -n "$p" ]; then
      prune+=(-path "$p" -prune -o)
    fi
  done
  find "$user_home" "${prune[@]}" -exec chown -h "$target_uid:$target_gid" {} +
fi

# Docker creates a missing mount point's parents root-owned, also inside a
# synced volume, where the user then could not extract the snapshot. Give
# the user every dir on the way from the outermost mounts up to the volume.
# A synced dir below a volume (+ in the stamp's name stands for /) may be one
# of the dirs Docker made, and so may its parents inside the volume.
# A failure only warns: a container that never starts cannot be fixed.
for stamp_file in "$user_home"/.image-sync/stamps/*; do
  key="${stamp_file##*/}"
  name="${key//+//}"
  dst="$user_home/$name"
  if ! mounts_under "$dst"; then
    echo "docker-entrypoint.sh: could not read the mounts under $dst; the dirs Docker made for them stay root-owned." >&2
    continue
  fi
  for rel in "${mps[@]}"; do
    for q in "${mps[@]}"; do
      case "$rel" in "$q"/*) continue 2 ;; esac
    done
    p="$rel"
    while [ "${p%/*}" != "$p" ]; do
      p="${p%/*}"
      chown -h "$target_uid:$target_gid" "$dst/$p" ||
        echo "docker-entrypoint.sh: could not chown $dst/$p; the image-sync copy may fail." >&2
    done
  done
  if [ "${#mps[@]}" -eq 0 ]; then
    continue
  fi
  while [ "${name%/*}" != "$name" ] && mounts_under "${dst%/*}"; do
    for q in "${mps[@]}"; do
      if [ "$q" = "${dst##*/}" ]; then
        break 2
      fi
    done
    chown -h "$target_uid:$target_gid" "$dst" ||
      echo "docker-entrypoint.sh: could not chown $dst; the image-sync copy may fail." >&2
    dst="${dst%/*}"
    name="${name%/*}"
  done
done

# join_gid GID adds the user to the group that has GID, creating host-<GID>
# when no group has it, and leaves the group's name in $group. The name carries
# the GID because /etc/group outlives a restart: one fixed name would clash once
# the host's GID changes.
join_gid() {
  group="$(getent group "$1" | cut -d: -f1 || true)"
  if [ -z "$group" ]; then
    group="host-$1"
    groupadd -o -g "$1" "$group" || return
  fi
  usermod -aG "$group" "$COCOON_USER"
}

# Docker socket group: when /var/run/docker.sock is bind-mounted, add the user
# to the group with the socket's GID. Resolved at runtime so the image carries
# no host docker gid. Must run before the setpriv drop so --init-groups picks
# the membership up.
if [ -S /var/run/docker.sock ]; then
  sock_gid="$(stat -c '%g' /var/run/docker.sock 2>/dev/null || true)"
  if [ -n "$sock_gid" ] && [ "$sock_gid" != "0" ]; then
    join_gid "$sock_gid"
  fi
fi

# Device groups: COCOON_GROUP_DEVICES holds the paths of the group_add
# "device:<path>" entries, joined with ":". The host's GIDs differ per machine,
# so they are read here. A failure only warns: a container that never starts
# cannot be entered to find the cause.
IFS=':' read -ra _devices <<<"${COCOON_GROUP_DEVICES:-}"
for p in "${_devices[@]}"; do
  msg="docker-entrypoint.sh: group_add device:$p:"
  if [ ! -c "$p" ] && [ ! -b "$p" ]; then
    echo "$msg not a device node in the container, so no group was added. Name one node, such as /dev/dri/renderD128, not a directory." >&2
    continue
  fi
  if ! gid="$(stat -Lc '%g' "$p")"; then
    echo "$msg could not read its GID, so no group was added." >&2
    continue
  fi
  # 0 is root's group; 65534 is what an id the user namespace does not map
  # (rootless Docker) shows as. Joining either would not be about the device.
  case "$gid" in
    0 | 65534)
      echo "$msg its GID is $gid, which is never added. If the user cannot open it, give the device a group of its own on the host (a udev rule) and recreate the container." >&2
      continue
      ;;
  esac
  case " $(id -G "$COCOON_USER") " in
    *" $gid "*) continue ;;
  esac
  if ! join_gid "$gid"; then
    echo "$msg could not add the user to GID $gid, so the device may not open." >&2
    continue
  fi
  if [ "$group" != "host-$gid" ]; then
    echo "$msg its GID $gid is the group $group in the container, so the user now also has what $group may do." >&2
  fi
done

# Drop privileges and re-exec this script as the unprivileged user.
if ! command -v setpriv >/dev/null 2>&1; then
  echo "docker-entrypoint.sh: setpriv not found (expected from util-linux)" >&2
  exit 1
fi
exec setpriv --reuid "$COCOON_USER" --regid "$COCOON_USER" \
  --init-groups --inh-caps=-all \
  env HOME="$user_home" USER="$COCOON_USER" LOGNAME="$COCOON_USER" \
  "$0" "$@"
