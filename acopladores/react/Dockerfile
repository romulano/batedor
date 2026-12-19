# Acoplador react (framework front-end JavaScript; o alvo de segurança é o lado servidor: SSR do
# react-dom/server e React Server Components). Herda do acoplador node a linguagem (parser,
# indexador, esqueleto, alcance declarativo e os modos de lab) e acrescenta só o que é do framework:
# o manifesto, a amostra, o lab da amostra (react, react-dom e react-server-dom-webpack publicados,
# instalados AQUI pelo lockfile, porque o autoteste roda sem rede), os controles e os prompts.
ARG BASE=batedor-acoplador-node:1
FROM ${BASE}
LABEL batedor.acoplador.contrato="1" \
      batedor.acoplador.nome="react"
# O que é do node sai: COPY só acrescenta, e amostra/controles/prompts do node confundiriam o autoteste.
RUN rm -rf /batedor/amostra /batedor/controle /batedor/prompts /batedor/manifesto.json /batedor/amostra-lab
COPY batedor/manifesto.json /batedor/manifesto.json
COPY batedor/amostra/ /batedor/amostra/
COPY batedor/controle/ /batedor/controle/
COPY batedor/prompts/ /batedor/prompts/
COPY batedor/amostra-lab/package.json batedor/amostra-lab/package-lock.json /batedor/amostra-lab/
RUN cd /batedor/amostra-lab \
 && HOME=/tmp npm ci --omit=dev --ignore-scripts --legacy-peer-deps --no-audit --no-fund --cache /tmp/npm-cache \
 && rm -rf /tmp/npm-cache \
 && node -e "console.log('react', require('/batedor/amostra-lab/node_modules/react/package.json').version)"
