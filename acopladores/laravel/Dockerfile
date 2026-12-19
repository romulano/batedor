# Acoplador Laravel (framework). Herda da base php a linguagem (parser, indexador, esqueleto
# e alcance declarativo) e acrescenta só o que é do framework: o manifesto, a amostra e os prompts.
ARG BASE=batedor-base-php:1
FROM ${BASE}
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="laravel"
COPY batedor/manifesto.json /batedor/manifesto.json
COPY batedor/amostra/ /batedor/amostra/
COPY batedor/prompts/ /batedor/prompts/
