#!/bin/sh
# Prepara as entradas do teste de paridade do mapa: para cada tag do dourado, extrai
# src/Illuminate da tag (git archive do clone do BATEDOR) e roda indexar + alcance do acoplador.
#   testdata/mapa/preparar-paridade.sh <clone-bare> <pasta-de-saida> [imagem]
set -eu
CLONE=$1; SAIDA=$2; IMG=${3:-batedor-acoplador-laravel:1}
TAGS=$(python3 -I -B -c "import gzip,json;print(' '.join(json.load(gzip.open('$(dirname "$0")/antigo.json.gz','rt'))['tags']))")
for t in $TAGS; do
  d=$SAIDA/$t
  [ -f "$d/saida/alcance.json" ] && continue
  rm -rf "$d"; mkdir -p "$d/fonte" "$d/saida"
  git -C "$CLONE" archive "$t" src/Illuminate | tar -x -C "$d/fonte"
  for c in indexar alcance; do
    docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
      -u "$(id -u):$(id -g)" -v "$d/fonte:/alvo:ro" -v "$d/saida:/saida" "$IMG" $c >/dev/null
  done
  echo "$t ok"
done
