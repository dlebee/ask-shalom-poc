# The agent's workspaces, run where its program runs.
#   list WORK [FOLDER...]         a line each: folder, state, repo, message. FOLDERs are repos deeper down.
#   add WORK NAME REPO BRANCH     makes the folder, or starts the clone and returns
# What was added is noted in $notes/NAME: repo, and for a clone pid, log and rc (its exit status).
notes="$HOME/.config/ask-shalom/workspaces"
what=$1 work=$2
shift 2
line() { printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$(printf '%s' "$4" | tr '\t\r\n' '   ')"; }

if [ "$what" = list ]; then
  cd "$work" 2>/dev/null || exit 0
  for n in "$notes"/*; do
    [ -d "$n" ] || continue
    name=${n##*/} repo=$(cat "$n/repo" 2>/dev/null)
    # In this order: a clone notes how it went before it is gone.
    ps -p "$(cat "$n/pid" 2>/dev/null)" -ww -o args= 2>/dev/null | grep -q ask-shalom-clone
    gone=$?
    if [ ! -f "$n/rc" ] && [ $gone != 0 ]; then
      echo 'interrupted: the agent was restarted' >"$n/log"
      echo 130 >"$n/rc"
    fi
    if [ ! -f "$n/rc" ]; then
      line "$name" cloning "$repo" ''
    elif [ "$(cat "$n/rc")" != 0 ]; then
      # Shown for an hour, unless it is tried again before.
      if [ -n "$(find "$n/rc" -mmin +60 2>/dev/null)" ]; then rm -rf "$n"
      else line "$name" failed "$repo" "$(grep -E '^(fatal|error|interrupted|sh|nohup):' "$n/log" | head -n 1)"; fi
    elif [ -d "$name" ] && [ ! -d "$name/.git" ]; then
      line "$name" '' "$repo" ''
    fi
  done
  for d in * "$@"; do
    [ -d "$d/.git" ] && line "$d" '' "$(git -C "$d" config --get remote.origin.url 2>/dev/null)" ''
  done
  echo end # whoever reads this may trim it: the last line has empty columns
  exit 0
fi

name=$1 repo=$2 branch=$3
n="$notes/$name" dir="$work/$name"
if [ -n "$repo" ] && [ -e "$dir" ] && ! rmdir "$dir" 2>/dev/null; then
  echo "there is a folder $name with files in it already"
  exit 1
fi
rm -rf "$n"
mkdir -p "$n" "$work" && printf '%s\n' "$repo" >"$n/repo" || exit 1
if [ -z "$repo" ]; then
  mkdir -p "$dir" && echo 0 >"$n/rc"
  exit
fi
# Into a hidden folder first: a half clone is no workspace. No prompt for a password, and no waiting for
# a server that sends nothing.
nohup sh -c ': ask-shalom-clone
  n=$1 dir=$2 repo=$3 branch=$4 tmp=$5
  rm -rf "$tmp"
  GIT_TERMINAL_PROMPT=0 git -c http.lowSpeedLimit=1000 -c http.lowSpeedTime=60 clone --depth 50 ${branch:+--branch "$branch"} -- "$repo" "$tmp" && [ ! -e "$dir" ] && mv "$tmp" "$dir"
  rc=$?
  [ $rc = 0 ] || rm -rf "$tmp"
  echo $rc >"$n/rc"
' ask-shalom-clone "$n" "$dir" "$repo" "$branch" "$work/.clone-$name" </dev/null >"$n/log" 2>&1 &
echo $! >"$n/pid"
