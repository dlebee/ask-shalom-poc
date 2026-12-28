#!/usr/bin/env bash
# Ask Shalom POC end to end, timed: both targets, a Claude Code agent on Kevaso and a Grok Build agent
# on Kubernetes, sessions started, sent to, read back and stopped through Shalom, agents deleted.
#
#   ./demo.sh chat    Shalom on local Qwen (ask-shalom chat; Ollama must be running)   [default]
#   ./demo.sh mcp     Claude Code as the MCP client (a per-run --mcp-config, nothing global)
#   ./demo.sh build   rebuild first: Kevaso binaries, images loaded into kind
#
# Needs: KEVASO_CONFIG (a kvo config with a certificate context), optional KEVASO_CONTEXT;
# KUBE_CONTEXT (default kind-ask-shalom-poc). The agents' CLIs aren't signed in: their login shows
# as missing and their sessions ask for a sign-in, which is expected.
set -euo pipefail
cd "$(dirname "$0")"

mode=${1:-chat}
: "${KEVASO_CONFIG:?set KEVASO_CONFIG to the kvo config of the Kevaso cluster}"
KEVASO_CONTEXT=${KEVASO_CONTEXT:-}
KUBE_CONTEXT=${KUBE_CONTEXT:-kind-ask-shalom-poc}
KEVASO_NS=${KEVASO_NS:-shalom-demo}
KUBE_NS=${KUBE_NS:-demo}

data=$PWD/.data/demo-$mode
rm -rf "$data" && mkdir -p "$data"
export ASK_SHALOM_CONFIG=$data/targets.json
times=$data/times.txt
S=$PWD/bin/ask-shalom

now() { python3 -c 'import time; print(time.time())'; }

# step NAME COMMAND...: run it, print its output, record its time.
step() {
  local name=$1; shift
  printf '\n\033[1m== %s\033[0m\n' "$name"
  local t0 rc=0; t0=$(now)
  "$@" || rc=$?
  local dt; dt=$(python3 -c "import time; print(f'{time.time()-$t0:.2f}')")
  printf '%-58s %7ss%s\n' "$name" "$dt" "$([ $rc = 0 ] || echo "  (exit $rc)")" | tee -a "$times"
}

if [ "$mode" = build ]; then
  sh deploy/kevaso/build.sh
  sh deploy/kubernetes/kind.sh "${KUBE_CONTEXT#kind-}"
  exit 0
fi

go build -o "$S" ./cmd/ask-shalom
kubectl --context "$KUBE_CONTEXT" get ns "$KUBE_NS" >/dev/null 2>&1 || kubectl --context "$KUBE_CONTEXT" create ns "$KUBE_NS"

# Shalom, one request at a time: the chat with local Qwen, or Claude Code with ask-shalom as its
# only MCP server.
mcp_json=$data/mcp.json
mkdir -p "$data/claude-cwd"
printf '{"mcpServers":{"ask-shalom":{"type":"stdio","command":"%s","args":["mcp","--log","%s"],"env":{"ASK_SHALOM_CONFIG":"%s"}}}}\n' \
  "$S" "$data/mcp.log" "$ASK_SHALOM_CONFIG" > "$mcp_json"
shalom() {
  if [ "$mode" = mcp ]; then
    # From an empty folder with Claude Code's own tools off: only Ask Shalom's tools exist, so a
    # request like "delete the agent builder" can't be read as a code change.
    (cd "$data/claude-cwd" && claude -p "$1" --model haiku --tools "" --mcp-config "$mcp_json" \
      --strict-mcp-config --allowedTools mcp__ask-shalom --no-session-persistence --output-format text)
  else
    "$S" chat --once "$1" --timing --no-memory
  fi
}

step "add target personal (kevaso)"  "$S" targets add personal --platform kevaso --config "$KEVASO_CONFIG" --context "$KEVASO_CONTEXT"
step "add target local-k8s (kubernetes)"  "$S" targets add local-k8s --platform kubernetes --config "${KUBECONFIG:-$HOME/.kube/config}" --context "$KUBE_CONTEXT"
step "install on personal"           "$S" targets install personal
step "install on local-k8s"          "$S" targets install local-k8s

step "shalom: create claude agent on personal" shalom "Create a new agent named builder, program claude, on target personal in namespace $KEVASO_NS, role: writes code."
step "shalom: create grok agent on local-k8s"     shalom "Create a new agent named reviewer, program grok, on target local-k8s in namespace $KUBE_NS, role: reviews code."
step "builder Ready (Kevaso VM + Claude Code install)" "$S" agents wait builder
step "reviewer Ready (local-k8s pod)"                       "$S" agents wait reviewer

for a in builder reviewer; do
  step "shalom: start session on $a" shalom "Start a new session named main on agent $a."
  step "shalom: send text to $a"     shalom "Tell $a in session main: hello from Shalom, what can you do?"
  sleep 3
  step "shalom: read $a back"        shalom "Read the output of agent $a, session main."
done
sleep 12 # the controllers copy login and session states into Agent.status every 10 s
step "shalom: what is going on"      shalom "What is going on with all my agents? Read their panes."
step "agents list (login, sessions)" "$S" agents list
step "login reported by the targets" sh -c "kubectl --context '$KUBE_CONTEXT' -n '$KUBE_NS' get agent reviewer -o jsonpath='reviewer: login={.status.login.state} sessions={.status.sessions}{\"\\n\"}'; KVO_CONFIG='$KEVASO_CONFIG' kvo get agent builder -n '$KEVASO_NS' -o json | python3 -c 'import json,sys; s=json.load(sys.stdin)[\"status\"]; print(\"builder: login=%s sessions=%s\" % (s.get(\"login\",{}).get(\"state\"), s.get(\"sessions\")))'"

for a in builder reviewer; do
  step "shalom: stop $a's session" shalom "Stop the session main of agent $a."
  step "shalom: delete agent $a"   shalom "Delete the agent $a."
done

# Whatever Shalom didn't delete, delete now, so the demo leaves nothing behind.
for a in builder reviewer; do "$S" agents delete "$a" >/dev/null 2>&1 && echo "cleanup: deleted $a" || true; done
step "agents list (after)" "$S" agents list

printf '\n\033[1mTimes (%s)\033[0m\n' "$mode"
cat "$times"
