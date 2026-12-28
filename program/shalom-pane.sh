#!/bin/sh
# shalom-pane TEXT [PERCENT]: write the status line of this session's pane in Ask Shalom.
# shalom-pane --page FILE: show an HTML page on it, kept up to date with the file. "" takes it away.
# shalom-pane: print what the pane says now.
if [ $# -gt 2 ]; then echo 'usage: shalom-pane "what you are doing" [percent done], or shalom-pane --page FILE.html' >&2; exit 2; fi
if [ -z "$SHALOM_SESSION" ]; then echo 'shalom-pane: not in an Ask Shalom session' >&2; exit 1; fi
tm() { tmux -S "${ASK_SHALOM_TMUX_SOCKET:-/run/ask-shalom/tmux.sock}" "$@"; }
if [ $# -eq 0 ]; then
  tm display-message -p -t "=$SHALOM_SESSION:" 'session: #{session_name}
title: #{@ask_shalom_title}
status line: #{?@ask_shalom_note,#{@ask_shalom_note},(empty)}
percent: #{?@ask_shalom_percent,#{@ask_shalom_percent},(none)}
page: #{?@ask_shalom_page,#{@ask_shalom_page},(none)}'
  exit
fi
set_option() { tm set-option -t "=$SHALOM_SESSION:" -- "$1" "$2"; }
if [ "$1" = --page ]; then
  if [ $# -ne 2 ]; then echo 'shalom-pane: which file? shalom-pane --page FILE.html' >&2; exit 2; fi
  if [ -z "$2" ]; then set_option @ask_shalom_page ""; exit; fi
  case $2 in *.html|*.htm|*.HTML|*.HTM) ;; *) echo 'shalom-pane: a page is an .html file' >&2; exit 2;; esac
  if [ ! -f "$2" ] || [ ! -r "$2" ]; then echo "shalom-pane: there is no file $2 to show" >&2; exit 1; fi
  set_option @ask_shalom_page "$(cd "$(dirname "$2")" && pwd)/$(basename "$2")" && echo 'The page is on the pane. It follows the file: change it and the user sees the new one within seconds.'
  exit
fi
p=${2%\%}
case $p in *[!0-9]*) echo 'shalom-pane: percent is a number from 0 to 100' >&2; exit 2;; esac
# tmux takes a ; at the end of a word as the end of the command.
text=$(printf '%s' "$1" | tr '\t\r\n' '   ' | sed 's/;*$//')
set_option @ask_shalom_note "$text" && set_option @ask_shalom_percent "$p"
