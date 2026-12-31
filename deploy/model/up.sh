#!/bin/zsh
# up.sh HOST NAME MODEL...: an Ollama behind a key on that worker of the cluster of $KVO_CONFIG. NAME leads to the worker.
set -e
: ${KVO_CONFIG:?say which cluster: KVO_CONFIG=...}
host=$1 name=$2; shift 2
sed "s/@HOST@/$host/; s/@NAME@/$name/; s/@MODELS@/$*/" ${0:A:h}/silo.yaml | kvo apply -f -
