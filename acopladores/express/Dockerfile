# Acoplador express (framework back-end JavaScript). Herda do acoplador node a linguagem (parser,
# indexador, esqueleto, alcance declarativo e os modos de lab) e acrescenta só o que é do framework:
# o manifesto, a amostra, o lab da amostra (o Express publicado, instalado AQUI pelo lockfile,
# porque o autoteste roda sem rede), os controles e os prompts.
ARG BASE=batedor-acoplador-node:1
FROM ${BASE}
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="express"
# O que é do node sai: COPY só acrescenta, e amostra/controles/prompts do node confundiriam o autoteste.
RUN rm -rf /batedor/amostra /batedor/controle /batedor/prompts /batedor/manifesto.json /batedor/amostra-lab
COPY batedor/manifesto.json /batedor/manifesto.json
COPY batedor/amostra/ /batedor/amostra/
COPY batedor/controle/ /batedor/controle/
COPY batedor/prompts/ /batedor/prompts/
COPY batedor/amostra-lab/package.json batedor/amostra-lab/package-lock.json batedor/amostra-lab/index.js /batedor/amostra-lab/
RUN cd /batedor/amostra-lab \
 && HOME=/tmp npm ci --omit=dev --ignore-scripts --no-audit --no-fund --cache /tmp/npm-cache \
 && rm -rf /tmp/npm-cache \
 && node -e "require('/batedor/amostra-lab'); console.log('express', require('/batedor/amostra-lab/node_modules/express/package.json').version)"
