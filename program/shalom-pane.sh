#!/bin/sh
# shalom-pane TEXT [PERCENT]: write the status line of this session's pane in Ask Shalom.
# shalom-pane: print what the pane says now.
if [ $# -gt 2 ]; then echo 'usage: shalom-pane "what you are doing" [percent done]' >&2; exit 2; fi
if [ -z "$SHALOM_SESSION" ]; then echo 'shalom-pane: not in an Ask Shalom session' >&2; exit 1; fi
tm() { tmux -S "${ASK_SHALOM_TMUX_SOCKET:-/run/ask-shalom/tmux.sock}" "$@"; }
if [ $# -eq 0 ]; then
  tm display-message -p -t "=$SHALOM_SESSION:" 'session: #{session_name}
title: #{@ask_shalom_title}
status line: #{?@ask_shalom_note,#{@ask_shalom_note},(empty)}
percent: #{?@ask_shalom_percent,#{@ask_shalom_percent},(none)}'
  exit
fi
p=${2%\%}
case $p in *[!0-9]*) echo 'shalom-pane: percent is a number from 0 to 100' >&2; exit 2;; esac
# tmux takes a ; at the end of a word as the end of the command.
text=$(printf '%s' "$1" | tr '\t\r\n' '   ' | sed 's/;*$//')
set_option() { tm set-option -t "=$SHALOM_SESSION:" -- "$1" "$2"; }
set_option @ask_shalom_note "$text" && set_option @ask_shalom_percent "$p"
