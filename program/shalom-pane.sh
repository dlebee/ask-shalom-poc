#!/bin/sh
# shalom-pane TEXT [PERCENT]: the status line of this session's pane in Ask Shalom.
if [ $# -lt 1 ] || [ $# -gt 2 ]; then echo 'usage: shalom-pane "what you are doing" [percent done]' >&2; exit 2; fi
if [ -z "$SHALOM_SESSION" ]; then echo 'shalom-pane: not in an Ask Shalom session' >&2; exit 1; fi
p=${2%\%}
case $p in *[!0-9]*) echo 'shalom-pane: percent is a number from 0 to 100' >&2; exit 2;; esac
# tmux takes a ; at the end of a word as the end of the command.
text=$(printf '%s' "$1" | tr '\t\r\n' '   ' | sed 's/;*$//')
set_option() { tmux -S "${ASK_SHALOM_TMUX_SOCKET:-/run/ask-shalom/tmux.sock}" set-option -t "=$SHALOM_SESSION:" -- "$1" "$2"; }
set_option @ask_shalom_note "$text" && set_option @ask_shalom_percent "$p"
