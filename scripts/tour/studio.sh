# Source from a fresh production directory, outside the Quack checkout.
export DISPLAY=${LILY_DISPLAY:-:182} HOME="$PWD/studio/home"
export XDG_CONFIG_HOME="$HOME/.config" XDG_STATE_HOME="$HOME/.local/state"
export XDG_CACHE_HOME="$HOME/.cache" XDG_DATA_HOME="$HOME/.local/share"
export XDG_RUNTIME_DIR="$PWD/studio/runtime" SDL_VIDEODRIVER=x11
export LIBGL_ALWAYS_SOFTWARE=1 QUACK_SCALE=2 LP_NUM_THREADS=3
export GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0 GOPROXY=off GOTELEMETRY=off
unset WAYLAND_DISPLAY GIT_DIR GIT_WORK_TREE GIT_CONFIG_GLOBAL SSH_AUTH_SOCK
# Use the same anonymous prompt in every recorded pane, including new splits.
unset ENV BASH_ENV
export SHELL=/bin/sh PS1='$ '
